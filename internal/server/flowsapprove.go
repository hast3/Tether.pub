package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Approval gate (slice 3): a "logic.approval" step asks on a Telegram channel (Approve / Deny buttons) and waits.
// Approve continues the wire; Deny or running out of time ends the run (state "denied" / "timed out").
// Destructive steps must have such a step somewhere before them, or be ticked "run without asking" (logged).
// Nothing here sends a machine command: the steps after the gate still go through dispatch as always.

const schemaFlowApprovals = `CREATE TABLE IF NOT EXISTS flow_approvals(token TEXT PRIMARY KEY, run TEXT NOT NULL, node TEXT NOT NULL, channel TEXT NOT NULL,
  answer TEXT NOT NULL DEFAULT '', who TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL);`

func init() { flowPorts["logic.approval"] = []string{"next"} }

// destructive steps change or stop things on a machine; they need an approval step before them (or noAsk).
func (s *Server) destructive(typ string, c map[string]any) bool {
	switch typ {
	case "action.script": // a script marked risky counts like a reboot
		sc := s.loadScripts(`WHERE id=?`, cfgStr(c, "script"))
		return len(sc) == 1 && sc[0].Risky
	case "action.power", "action.compose", "action.community": // a community script runs third-party code as root
		return true
	case "action.service":
		return inList(cfgStr(c, "op"), "stop", "restart") || (cfgStr(c, "op") == "startup" && cfgStr(c, "mode") == "disabled")
	case "action.updates":
		return inList(cfgStr(c, "op"), "install_all", "install_security")
	}
	return false
}

// before returns every step that can run earlier on a path to id.
func before(d flowDoc, id string) map[string]bool {
	seen, todo := map[string]bool{}, []string{id}
	for len(todo) > 0 {
		cur := todo[0]
		todo = todo[1:]
		for _, e := range d.Edges {
			if e.To == cur && !seen[e.From] {
				seen[e.From] = true
				todo = append(todo, e.From)
			}
		}
	}
	return seen
}

// everyPathAsks: an approval step (not switched off) must sit on every route into n, so a second wire cannot sneak round the gate.
func everyPathAsks(d flowDoc, n string, byID map[string]*flowNode) bool {
	memo := map[string]bool{}
	var walk func(id string) bool // true when every route into id passes an approval step
	walk = func(id string) bool {
		if v, ok := memo[id]; ok {
			return v
		}
		in, all := 0, true
		for _, e := range d.Edges {
			if e.To == id {
				in++
				if f := byID[e.From]; !(f.Type == "logic.approval" && f.Cfg["disabled"] != true) {
					all = all && walk(e.From)
				}
			}
		}
		memo[id] = in > 0 && all
		return memo[id]
	}
	return walk(n)
}

// approvedBefore: at run time, some approval step before this one has really been approved in this run.
func (s *Server) approvedBefore(d flowDoc, nr map[string]*nodeRun, id string) bool {
	for _, n := range d.Nodes {
		if r := nr[n.ID]; n.Type == "logic.approval" && r != nil && r.Out.Answer == "approved" && before(d, id)[n.ID] {
			return true
		}
	}
	return false
}

// validateGates checks the approval step itself and that every destructive step is behind one. It reports whether a
// step runs without asking (that save needs the explicit confirm).
func (s *Server) validateGates(d flowDoc, byID map[string]*flowNode) (bad string, noAsk bool) {
	for _, n := range d.Nodes {
		if n.Type == "logic.approval" {
			var typ string
			if s.db.QueryRow(`SELECT type FROM channels WHERE id=?`, cfgStr(n.Cfg, "channel")).Scan(&typ) != nil || typ != "telegram" {
				return "an Ask first step needs a Telegram channel (set one up in Settings)", false
			}
			if m := cfgInt(n.Cfg, "minutes"); m < 1 || m > 1440 {
				return "an Ask first step waits 1 minute to 24 hours", false
			}
			if len(cfgStr(n.Cfg, "text")) > 500 {
				return "the Ask first message is too long (max 500 characters)", false
			}
			continue
		}
		if !s.destructive(n.Type, n.Cfg) || n.Cfg["disabled"] == true {
			continue
		}
		if n.Cfg["noAsk"] == true {
			noAsk = true
		} else if !everyPathAsks(d, n.ID, byID) {
			return "Add an Ask first step before " + nodeTitle(n.Type) + " (every wire into it must pass one), or tick 'run without asking' on it (this flow only, logged)", false
		}
	}
	return "", noAsk
}

// nodeTitle names a step type in plain words for refusals.
func nodeTitle(typ string) string {
	return map[string]string{"action.power": "Reboot / shut down", "action.service": "this Service step", "action.script": "this risky script", "action.updates": "this Updates step", "action.compose": "Deploy stack", "action.community": "Community script"}[typ]
}

// startApproval sends the question and parks the step in "waiting".
func (s *Server) startApproval(f flowRow, d flowDoc, n flowNode, run string, dry bool) *nodeRun {
	c := n.Cfg
	if dry {
		return okNode("next", "TEST: would ask on Telegram and wait")
	}
	var ch *channel
	for _, x := range s.loadChannels() {
		if x.ID == cfgStr(c, "channel") && x.Type == "telegram" {
			x := x
			ch = &x
		}
	}
	if ch == nil {
		s.flowAlert(f, "global", "Ask first: the Telegram channel is gone", true)
		return failNode("the Telegram channel is gone")
	}
	var next []string // what the person is agreeing to, in plain words
	for _, e := range d.Edges {
		for _, x := range d.Nodes {
			if e.From == n.ID && e.To == x.ID {
				w := nodeTitle(x.Type)
				if w == "" {
					w = strings.TrimPrefix(strings.TrimPrefix(x.Type, "action."), "logic.")
				}
				if op := cfgStr(x.Cfg, "op"); op != "" {
					w += " (" + op + ")"
				}
				next = append(next, w)
			}
		}
	}
	text := cfgStr(c, "text")
	if text == "" {
		text = "OK to go on?"
	}
	text = strings.ReplaceAll(text, "{flow}", f.Name)
	text = fmt.Sprintf("Flow \"%s\" is waiting for you.\n%s\nNext: %s\nThe run is cancelled if nobody answers in %d min.", f.Name, text, strings.Join(next, ", "), cfgInt(c, "minutes"))
	tok := randToken(10)
	s.db.Exec(`INSERT INTO flow_approvals(token,run,node,channel,created) VALUES(?,?,?,?,?)`, tok, run, n.ID, ch.ID, now())
	kb := jsonBody(map[string]any{"inline_keyboard": [][]map[string]string{{{"text": "Approve", "callback_data": "ap:" + tok + ":a"}, {"text": "Deny", "callback_data": "ap:" + tok + ":d"}}}})
	res := postOut(*ch, telegramAPI+"/bot"+ch.secret+"/sendMessage", "application/x-www-form-urlencoded",
		url.Values{"chat_id": {ch.Cfg["chat"]}, "text": {short(text, 1000)}, "reply_markup": {kb}}.Encode(), nil)
	if res != "sent" {
		s.db.Exec(`DELETE FROM flow_approvals WHERE token=?`, tok)
		s.flowAlert(f, "global", "Ask first: "+res, true)
		return failNode("could not ask: " + res)
	}
	m := int64(cfgInt(c, "minutes"))
	return &nodeRun{State: "waiting", Started: now(), Until: now() + m*60, Out: nodeOut{Ref: tok, Text: fmt.Sprintf("waiting for approval on Telegram (%d min)", m)}}
}

// pollApproval settles a waiting approval step from its stored answer or the clock. It reports whether it changed.
func (s *Server) pollApproval(f flowRow, cur *nodeRun) bool {
	ans, who := "", ""
	read := func() bool {
		return s.db.QueryRow(`SELECT answer,who FROM flow_approvals WHERE token=?`, cur.Out.Ref).Scan(&ans, &who) == nil
	}
	if !read() {
		*cur = *failNode("the approval record is gone")
		return true
	}
	if ans == "" && now() >= cur.Until {
		s.db.Exec(`UPDATE flow_approvals SET answer='timeout' WHERE token=? AND answer=''`, cur.Out.Ref) // an answer that raced us wins
		read()
	}
	switch ans {
	case "":
		return false
	case "approve":
		*cur = *okNode("next", "approved by "+who)
		cur.Out.Answer = "approved"
		s.flowAlert(f, "global", "", false)
	case "deny":
		*cur = *failNode("denied by " + who + ": the run is cancelled")
		cur.Out.Answer = "denied"
	default:
		*cur = *failNode("nobody approved in time: the run is cancelled" + s.tgNote(cur.Out.Ref))
		cur.Out.Answer = "timeout"
		s.flowAlert(f, "global", "Ask first: nobody approved in time", true)
	}
	return true
}

// tgNote adds the last Telegram read error (if any) to a timeout message, so a broken bot shows up in the run.
func (s *Server) tgNote(tok string) string {
	var ch string
	s.db.QueryRow(`SELECT channel FROM flow_approvals WHERE token=?`, tok).Scan(&ch)
	if e, _, ok := s.stateGet("tgerr|" + ch); ok && e != "" {
		return " (could not read Telegram replies: " + e + ")"
	}
	return ""
}

// answerApproval records approve/deny for a token. It returns a plain refusal, or "" when it was taken.
func (s *Server) answerApproval(tok, answer, who string) string {
	var run, node, prev string
	if s.db.QueryRow(`SELECT run,node,answer FROM flow_approvals WHERE token=?`, tok).Scan(&run, &node, &prev) != nil {
		return "this question is no longer valid"
	}
	var st string
	s.db.QueryRow(`SELECT state FROM flow_node_runs WHERE run=? AND node=?`, run, node).Scan(&st)
	switch {
	case prev != "":
		return "already answered (" + prev + ")"
	case st != "waiting":
		return "this run is no longer waiting"
	}
	if r, _ := s.db.Exec(`UPDATE flow_approvals SET answer=?,who=? WHERE token=? AND answer=''`, answer, who, tok); r != nil {
		if n, _ := r.RowsAffected(); n == 0 {
			return "already answered"
		}
	}
	var fl string
	s.db.QueryRow(`SELECT flow FROM flow_runs WHERE id=?`, run).Scan(&fl)
	f, _ := s.loadFlow(fl)
	s.audit(who, "flow."+answer, f.Name+" run "+run+" step "+node, "")
	s.advanceRun(run)
	return ""
}

// handleAnswerApproval is the web page's Approve / Deny (logged-in users only).
func (s *Server) handleAnswerApproval(w http.ResponseWriter, r *http.Request) {
	var in struct{ Node, Answer string }
	if !readJSON(r, &in) || !inList(in.Answer, "approve", "deny") {
		http.Error(w, "bad request", 400)
		return
	}
	var tok string
	if s.db.QueryRow(`SELECT token FROM flow_approvals WHERE run=? AND node=?`, r.PathValue("run"), in.Node).Scan(&tok) != nil {
		http.Error(w, "nothing is waiting there", 404)
		return
	}
	if bad := s.answerApproval(tok, in.Answer, user(r)); bad != "" {
		http.Error(w, bad, 409)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// tgCall is a Telegram Bot API call that returns the "result" field.
func tgCall(c channel, method string, form url.Values) (json.RawMessage, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", telegramAPI+"/bot"+c.secret+"/"+method, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, "bad address"
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, redact(err.Error(), c.secret)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Ok          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	json.Unmarshal(b, &out)
	if !out.Ok {
		return nil, redact(fmt.Sprintf("%d %s", resp.StatusCode, out.Description), c.secret)
	}
	return out.Result, ""
}

// pollApprovals reads button presses for every Telegram channel that has a question open. Only the configured chat counts.
func (s *Server) pollApprovals() {
	rows, _ := s.db.Query(`SELECT DISTINCT channel FROM flow_approvals WHERE answer=''`)
	var ids []string
	for rows != nil && rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if rows != nil {
		rows.Close()
	}
	if len(ids) == 0 {
		return
	}
	chans := s.loadChannels()
	for _, id := range ids {
		for _, c := range chans {
			if c.ID == id && c.Type == "telegram" {
				s.pollTelegram(c)
			}
		}
	}
}

func (s *Server) pollTelegram(c channel) {
	off, _, _ := s.stateGet("tgoff|" + c.ID)
	form := url.Values{"timeout": {"0"}, "allowed_updates": {`["callback_query"]`}}
	if off != "" {
		form.Set("offset", off)
	}
	res, bad := tgCall(c, "getUpdates", form)
	s.stateSet("tgerr|"+c.ID, bad, "")
	if bad != "" {
		return
	}
	var ups []struct {
		ID int64 `json:"update_id"`
		CB *struct {
			ID   string `json:"id"`
			Data string `json:"data"`
			From struct {
				ID       int64  `json:"id"`
				Username string `json:"username"`
			} `json:"from"`
			Message struct {
				ID   int64 `json:"message_id"`
				Chat struct {
					ID int64 `json:"id"`
				} `json:"chat"`
			} `json:"message"`
		} `json:"callback_query"`
	}
	json.Unmarshal(res, &ups)
	for _, u := range ups {
		s.stateSet("tgoff|"+c.ID, strconv.FormatInt(u.ID+1, 10), "")
		cb := u.CB
		p := []string{}
		if cb != nil {
			p = strings.Split(cb.Data, ":")
		}
		if cb == nil || len(p) != 3 || p[0] != "ap" {
			continue
		}
		reply := ""
		var chn string
		s.db.QueryRow(`SELECT channel FROM flow_approvals WHERE token=?`, p[1]).Scan(&chn)
		switch {
		case chn != c.ID:
			reply = "This question is not valid here."
		case strconv.FormatInt(cb.Message.Chat.ID, 10) != c.Cfg["chat"]:
			reply = "Only the Tether chat can answer this." // a button pressed from anywhere else is refused
		default:
			who := "telegram:" + cb.From.Username
			if cb.From.Username == "" {
				who = "telegram:" + strconv.FormatInt(cb.From.ID, 10)
			}
			ans := map[string]string{"a": "approve", "d": "deny"}[p[2]]
			if ans == "" {
				reply = "Unknown answer."
			} else if bad := s.answerApproval(p[1], ans, who); bad != "" {
				reply = bad
			} else {
				reply = map[string]string{"approve": "Approved.", "deny": "Denied: the run is cancelled."}[ans]
				tgCall(c, "editMessageReplyMarkup", url.Values{"chat_id": {c.Cfg["chat"]}, "message_id": {strconv.FormatInt(cb.Message.ID, 10)}, "reply_markup": {`{"inline_keyboard":[]}`}})
			}
		}
		tgCall(c, "answerCallbackQuery", url.Values{"callback_query_id": {cb.ID}, "text": {reply}})
	}
}
