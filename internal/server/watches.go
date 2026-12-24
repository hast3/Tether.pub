package server

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Watches: a TCP port that should answer ("service down") or a TLS certificate that should not
// expire soon. The server checks from where it runs, so any host works, with or without an agent.
// Not covered: a service or process by name on a machine (that would need the agent; port checks cover most).

type wstat struct {
	fails    int    // checks in a row that failed
	checked  int64  // last cert read (unix)
	notAfter int64  // cert expiry (unix), 0 = unknown
	err      string // last failure
}

type watch struct {
	ID, Kind, Name, Host string
	Port                 int
	Days                 string
}

var hostOK = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,253}$`)

const certEvery = 30 * time.Minute

func (s *Server) loadWatches() []watch {
	var out []watch
	rows, err := s.db.Query(`SELECT id,kind,name,host,port,days FROM watches ORDER BY name`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var w watch
		rows.Scan(&w.ID, &w.Kind, &w.Name, &w.Host, &w.Port, &w.Days)
		out = append(out, w)
	}
	return out
}

func certDays(list string) []int {
	var out []int
	for _, p := range strings.Split(list, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n > 0 && n <= 365 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		out = []int{14, 3}
	}
	return out
}

// checkWatches runs every watch (in parallel, a dead host must not stall the others) and raises changes.
func (s *Server) checkWatches(t int64) {
	ws := s.loadWatches()
	var wg sync.WaitGroup
	for _, w := range ws {
		s.wmu.Lock()
		st := s.wstate[w.ID]
		if st == nil {
			st = &wstat{}
			s.wstate[w.ID] = st
		}
		due := w.Kind == "port" || t-st.checked >= int64(certEvery/time.Second)
		s.wmu.Unlock()
		if !due {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			addr := net.JoinHostPort(w.Host, strconv.Itoa(w.Port))
			var err error
			var na int64
			if w.Kind == "port" {
				var c net.Conn
				if c, err = net.DialTimeout("tcp", addr, 4*time.Second); err == nil {
					c.Close()
				}
			} else {
				na, err = certExpiry(addr, w.Host)
			}
			s.wmu.Lock()
			if err != nil {
				st.fails++
				st.err = redact(err.Error())
			} else {
				st.fails, st.err = 0, ""
				if w.Kind == "cert" {
					st.notAfter = na
				}
			}
			st.checked = t
			s.wmu.Unlock()
		}()
	}
	wg.Wait()
	for _, w := range ws {
		s.wmu.Lock()
		st := *s.wstate[w.ID]
		s.wmu.Unlock()
		for _, c := range watchConds(w, st, t) {
			s.raise("global", w.Name, c, t)
		}
	}
}

func certExpiry(addr, host string) (int64, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	// InsecureSkipVerify: we want the expiry date even of a self-signed or already expired certificate.
	c, err := tls.DialWithDialer(&d, "tcp", addr, &tls.Config{InsecureSkipVerify: true, ServerName: host})
	if err != nil {
		return 0, err
	}
	defer c.Close()
	certs := c.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return 0, fmt.Errorf("no certificate offered")
	}
	return certs[0].NotAfter.Unix(), nil
}

// watchConds turns one watch's last result into alert rules. A few failed checks in a row do not alert: missesToAlert in a row do.
func watchConds(w watch, st wstat, t int64) []cond {
	addr := net.JoinHostPort(w.Host, strconv.Itoa(w.Port))
	if w.Kind == "port" {
		c := cond{Kind: "svc:" + w.ID, Label: "Service not answering", Known: true, Detail: addr + " answers"}
		switch {
		case st.fails >= missesToAlert:
			c.Firing, c.Detail = true, addr+": "+st.err
		case st.fails > 0:
			c.Known = false // one miss: wait for the next check
		}
		return []cond{c}
	}
	if st.checked == 0 {
		return nil
	}
	read := cond{Kind: "cert:" + w.ID + ":err", Label: "Certificate cannot be read", Known: true, Detail: addr + " certificate read"}
	if st.fails >= missesToAlert {
		read.Firing, read.Detail = true, addr+": "+st.err
	} else if st.fails > 0 {
		read.Known = false
	}
	out := []cond{read}
	if st.notAfter == 0 {
		return out
	}
	left := (st.notAfter - t) / 86400
	when := fmt.Sprintf("expires %s, %d days left", time.Unix(st.notAfter, 0).Format("2006-01-02"), left)
	if st.notAfter < t {
		when = fmt.Sprintf("expired %s", time.Unix(st.notAfter, 0).Format("2006-01-02"))
	}
	for _, d := range certDays(w.Days) {
		out = append(out, cond{Kind: fmt.Sprintf("cert:%s:%d", w.ID, d), Label: fmt.Sprintf("Certificate on %s expires within %d days", addr, d), Known: st.fails == 0, Firing: st.notAfter-t < int64(d)*86400, Detail: when})
	}
	return out
}

func (s *Server) watchView() []map[string]any {
	out := []map[string]any{}
	for _, w := range s.loadWatches() {
		s.wmu.Lock()
		var st wstat
		if p := s.wstate[w.ID]; p != nil {
			st = *p
		}
		s.wmu.Unlock()
		var firing int
		s.db.QueryRow(`SELECT COUNT(*) FROM alert_state WHERE machine='global' AND firing=1 AND (kind=? OR kind LIKE ?)`, "svc:"+w.ID, "cert:"+w.ID+":%").Scan(&firing)
		status := "not checked yet"
		switch {
		case st.checked == 0:
		case st.err != "":
			status = "problem: " + st.err
		case w.Kind == "cert" && st.notAfter > 0:
			status = fmt.Sprintf("expires %s", time.Unix(st.notAfter, 0).Format("2006-01-02"))
		case w.Kind == "port":
			status = "answering"
		}
		out = append(out, map[string]any{"id": w.ID, "kind": w.Kind, "name": w.Name, "host": w.Host, "port": w.Port, "days": w.Days, "status": status, "firing": firing > 0})
	}
	return out
}

func (s *Server) handleSaveWatch(w http.ResponseWriter, r *http.Request) {
	var in watch
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name, in.Host = strings.TrimSpace(in.Name), strings.TrimSpace(in.Host)
	if in.Kind == "cert" && in.Port == 0 {
		in.Port = 443
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM watches`).Scan(&n)
	switch {
	case in.Kind != "port" && in.Kind != "cert":
		http.Error(w, "kind must be port or cert", 400)
	case in.Name == "" || len(in.Name) > 60 || strings.ContainsAny(in.Name, "\r\n\x00"):
		http.Error(w, "need a name (max 60 characters)", 400)
	case !hostOK.MatchString(in.Host):
		http.Error(w, "host: a name or IP address, letters, numbers, . - : only", 400)
	case in.Port < 1 || in.Port > 65535:
		http.Error(w, "port must be 1 to 65535", 400)
	case n >= 50 && in.ID == "":
		http.Error(w, "at most 50 watches", 400)
	default:
		days := ""
		if in.Kind == "cert" {
			ds := []string{}
			for _, d := range certDays(in.Days) {
				ds = append(ds, strconv.Itoa(d))
			}
			days = strings.Join(ds, ",")
		}
		if in.ID == "" {
			in.ID = randToken(5)
		}
		s.db.Exec(`INSERT INTO watches(id,kind,name,host,port,days,created) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET kind=excluded.kind,name=excluded.name,host=excluded.host,port=excluded.port,days=excluded.days`, in.ID, in.Kind, in.Name, in.Host, in.Port, days, now())
		s.wmu.Lock()
		delete(s.wstate, in.ID) // a changed target starts clean
		s.wmu.Unlock()
		s.audit(user(r), "watch.save", fmt.Sprintf("%s %s %s:%d", in.Kind, in.Name, in.Host, in.Port), clientIP(r))
		writeJSON(w, 200, map[string]string{"id": in.ID})
	}
}

func (s *Server) handleDeleteWatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, _ := s.db.Exec(`DELETE FROM watches WHERE id=?`, id)
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM alert_state WHERE machine='global' AND (kind=? OR kind LIKE ?)`, "svc:"+id, "cert:"+id+":%")
	s.wmu.Lock()
	delete(s.wstate, id)
	s.wmu.Unlock()
	s.audit(user(r), "watch.delete", id, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
