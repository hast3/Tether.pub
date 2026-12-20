package hv

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vmware/govmomi/vim25"
)

// esxiLink is the page of the host's own web client for one VM: a standalone host's /ui, or vCenter's.
func esxiLink(c *vim25.Client, moid, instanceUUID string) string {
	base := "https://" + c.URL().Host
	if c.ServiceContent.About.ApiType == "VirtualCenter" {
		return fmt.Sprintf("%s/ui/app/vm;nav=h/urn:vmomi:VirtualMachine:%s:%s/summary", base, moid, c.ServiceContent.About.InstanceUuid)
	}
	return base + "/ui/#/host/vms/" + moid
}

// Screenshot asks an ESXi host for the VM's current console picture (a JPEG). Read-only. vCenter has no such
// page: point the connection at the host that runs the VM.
func (e *esxi) Screenshot(ctx context.Context, name string) ([]byte, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer cl.Logout(ctx)
	if cl.ServiceContent.About.ApiType == "VirtualCenter" {
		return nil, errors.New("the console picture is only available when the connection is an ESXi host, not vCenter")
	}
	vm, err := esxiVM(ctx, cl.Client, name)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "https", Host: cl.URL().Host, Path: "/screen", RawQuery: url.Values{"id": {vm.Reference().Value}}.Encode()}
	req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	req.SetBasicAuth(e.c.User, e.c.Secret)
	hc := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: e.c.Insecure}}}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, errText(err, e.c.Secret)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 || !strings.HasPrefix(http.DetectContentType(b), "image/") {
		return nil, fmt.Errorf("the host gave no picture (%d): a powered-off VM has none, and the login needs the Interact, Console interaction privilege", resp.StatusCode)
	}
	return b, nil
}
