package hv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"

	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/govmomi/vim25/types"
)

var (
	isoPath  = regexp.MustCompile(`^\[[^\]\x00]{1,80}\] [^\x00]{1,300}\.iso$`)
	isoName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]{0,98}\.iso$`)
	hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
)

// esxiISO puts an ISO from a datastore into the VM's CD drive (adding a drive if it has none) or empties the drive.
func esxiISO(ctx context.Context, vm *object.VirtualMachine, a Action) (string, error) {
	devs, err := vm.Device(ctx)
	if err != nil {
		return "", err
	}
	cd, cerr := devs.FindCdrom("")
	if a.Kind == "iso-detach" {
		if cerr != nil {
			return "", errors.New("this VM has no CD drive")
		}
		return "CD drive emptied", vm.EditDevice(ctx, devs.EjectIso(cd))
	}
	if !isoPath.MatchString(a.Arg) || strings.Contains(a.Arg, "..") {
		return "", errors.New(`the ISO must look like "[datastore] folder/name.iso"`)
	}
	if cerr != nil {
		ide, err := devs.FindIDEController("")
		if err != nil {
			return "", fmt.Errorf("no IDE controller to put a CD drive on: %w", err)
		}
		if cd, err = devs.CreateCdrom(ide); err != nil {
			return "", err
		}
		cd = devs.InsertIso(cd, a.Arg)
		cd.Connectable.StartConnected, cd.Connectable.Connected = true, true
		return "CD drive added with " + a.Arg, vm.AddDevice(ctx, cd)
	}
	cd = devs.InsertIso(cd, a.Arg)
	cd.Connectable.StartConnected, cd.Connectable.Connected = true, true
	return a.Arg + " is in the CD drive", vm.EditDevice(ctx, cd)
}

type ISOFile struct {
	Path string `json:"path"` // "[ds] folder/name.iso"
	MB   int64  `json:"mb"`
}

// esxiISOs lists every .iso on every datastore (read only).
type ISOList struct {
	Datastores []string `json:"datastores"`
	Files      []ISOFile `json:"files"`
}

func esxiISOs(ctx context.Context, c *vim25.Client) (any, error) {
	f := find.NewFinder(c, true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return nil, err
	}
	f.SetDatacenter(dc)
	dss, err := f.DatastoreList(ctx, "*")
	if err != nil {
		return nil, err
	}
	out := ISOList{Datastores: []string{}, Files: []ISOFile{}}
	for _, ds := range dss {
		out.Datastores = append(out.Datastores, ds.Name())
		b, err := ds.Browser(ctx)
		if err != nil {
			continue
		}
		t, err := b.SearchDatastoreSubFolders(ctx, "["+ds.Name()+"]", &types.HostDatastoreBrowserSearchSpec{MatchPattern: []string{"*.iso"}, Details: &types.FileQueryFlags{FileSize: true}})
		if err != nil {
			continue
		}
		res, err := t.WaitForResult(ctx, nil)
		if err != nil {
			continue
		}
		for _, r := range res.Result.(types.ArrayOfHostDatastoreBrowserSearchResults).HostDatastoreBrowserSearchResults {
			dir := strings.Replace(strings.TrimRight(r.FolderPath, "/"), "]/", "] ", 1) // the simulator writes "[ds]/dir", a host "[ds] dir"
			if !strings.HasSuffix(dir, "] ") && !strings.HasSuffix(dir, "]") {
				dir += "/"
			} else if strings.HasSuffix(dir, "]") {
				dir += " "
			}
			for _, fi := range r.File {
				p := fi.GetFileInfo()
				out.Files = append(out.Files, ISOFile{Path: dir + p.Path, MB: p.FileSize >> 20})
			}
		}
	}
	return out, nil
}

// UploadISO streams an ISO to "[datastore] ISO/name.iso" (the folder is made if missing). It never overwrites.
func (e *esxi) UploadISO(ctx context.Context, datastore, name string, r io.Reader, size int64) (string, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return "", err
	}
	defer cl.Logout(ctx)
	out, err := esxiUpload(ctx, cl.Client, datastore, name, r, size)
	if err != nil {
		return "", errText(err, e.c.Secret)
	}
	return out, nil
}

func esxiUpload(ctx context.Context, c *vim25.Client, datastore, name string, r io.Reader, size int64) (string, error) {
	if !isoName.MatchString(name) || size <= 0 {
		return "", errors.New("the file must be a .iso with a plain name (letters, digits, dot, dash, space) and a known size")
	}
	f := find.NewFinder(c, true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return "", err
	}
	f.SetDatacenter(dc)
	ds, err := f.Datastore(ctx, datastore)
	if err != nil {
		return "", fmt.Errorf("datastore %q not found", datastore)
	}
	path := "ISO/" + name
	if _, err := ds.Stat(ctx, path); err == nil {
		return "", errors.New(name + " is already on " + datastore + "; Tether never overwrites")
	}
	if err := object.NewFileManager(c).MakeDirectory(ctx, ds.Path("ISO"), dc, true); err != nil && !strings.Contains(err.Error(), "xist") {
		return "", err
	}
	up := soap.DefaultUpload // a bare soap.Upload{} has no method
	up.ContentLength = size
	if err := ds.Upload(ctx, r, path, &up); err != nil {
		return "", err
	}
	return ds.Path(path), nil
}

// esxiTemplate turns a powered-off VM into a template, or a template back into a VM.
func esxiTemplate(ctx context.Context, vm *object.VirtualMachine, i VMInfo, a Action) (string, error) {
	if a.Kind == "to-template" {
		if i.Power != "off" {
			return "", errors.New("shut the VM down first: only a powered-off VM becomes a template")
		}
		return "now a template", vm.MarkAsTemplate(ctx)
	}
	f := find.NewFinder(vm.Client(), true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return "", err
	}
	f.SetDatacenter(dc)
	pool, err := pickPool(ctx, f)
	if err != nil {
		return "", err
	}
	return "now a normal VM again (powered off)", vm.MarkAsVirtualMachine(ctx, *pool, nil)
}

// cloneCustomization builds the Linux first-boot settings (hostname, optional fixed IP) or nil when none were asked for.
func cloneCustomization(c CloneSpec) (*types.CustomizationSpec, error) {
	if c.Hostname == "" && c.IP == "" {
		return nil, nil
	}
	if c.Hostname == "" || !hostName.MatchString(c.Hostname) {
		return nil, errors.New("the hostname must be letters, digits and dashes (up to 63), not starting or ending with a dash")
	}
	adapter := types.CustomizationIPSettings{Ip: &types.CustomizationDhcpIpGenerator{}}
	var dns []string
	if c.IP != "" {
		ip, mask, gw := net.ParseIP(c.IP), net.ParseIP(c.Netmask), net.ParseIP(c.Gateway)
		if ip.To4() == nil || mask.To4() == nil || (c.Gateway != "" && gw.To4() == nil) {
			return nil, errors.New("a fixed address needs a valid IPv4 address and netmask (and gateway, if given)")
		}
		adapter = types.CustomizationIPSettings{Ip: &types.CustomizationFixedIp{IpAddress: c.IP}, SubnetMask: c.Netmask}
		if c.Gateway != "" {
			adapter.Gateway = []string{c.Gateway}
		}
		if c.DNS != "" {
			if net.ParseIP(c.DNS) == nil {
				return nil, errors.New("the DNS server must be an IP address")
			}
			dns = []string{c.DNS}
		}
	}
	return &types.CustomizationSpec{
		Identity:         &types.CustomizationLinuxPrep{HostName: &types.CustomizationFixedName{Name: c.Hostname}, Domain: "localdomain", TimeZone: "UTC"},
		GlobalIPSettings: types.CustomizationGlobalIPSettings{DnsServerList: dns},
		NicSettingMap:    []types.CustomizationAdapterMapping{{Adapter: adapter}},
	}, nil
}

// pickPool: the default resource pool, or on a vCenter with several clusters the first one (shortcut: no pool picker, add one when a second cluster is used).
func pickPool(ctx context.Context, f *find.Finder) (*object.ResourcePool, error) {
	pool, err := f.DefaultResourcePool(ctx)
	if err != nil {
		pools, perr := f.ResourcePoolList(ctx, "*")
		if perr != nil || len(pools) == 0 {
			return nil, fmt.Errorf("no resource pool: %w", err)
		}
		pool = pools[0]
	}
	return pool, nil
}
