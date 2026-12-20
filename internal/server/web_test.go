package server

import (
	"os/exec"
	"testing"
)

// Runs the machines list sort/filter self-check in node (skipped where node is not installed).
func TestMachineListJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	js := `const {listMachines}=require("./web/machinelist.js");const assert=require("assert");const n=Date.now()/1000;
const L=[{name:"b-win",os:"windows",online:true,lastSeen:n-5,backups:[{checked:true,newest:n-100}]},
{name:"a-lin",os:"linux",online:false,lastSeen:n-900,backups:[{checked:true,newest:n-9000}],patches:{pending:4}},
{name:"c-lin",os:"linux",online:true,lastSeen:n-1}];
const names=(o)=>listMachines(L,o).map(m=>m.name).join();
assert.strictEqual(names({}),"a-lin,b-win,c-lin");
assert.strictEqual(names({q:" LIN "}),"a-lin,c-lin");
assert.strictEqual(names({os:"windows"}),"b-win");
assert.strictEqual(names({sort:"status"}),"b-win,c-lin,a-lin");
assert.strictEqual(names({sort:"seen"}),"c-lin,b-win,a-lin");
assert.strictEqual(names({sort:"backup"}),"a-lin,b-win,c-lin");
assert.strictEqual(names({sort:"updates"}),"a-lin,b-win,c-lin");
assert.strictEqual(names({sort:"nonsense"}),"a-lin,b-win,c-lin");
L[0].id="1";L[1].id="2";L[2].id="3";assert.strictEqual(names({sort:"custom",order:["3","1"]}),"c-lin,b-win,a-lin");assert.strictEqual(names({sort:"custom"}),"a-lin,b-win,c-lin");
L[2].hello={virt:"kvm"};const vm=m=>m.name==="a-lin";
const nv=(k)=>listMachines(L,{kind:k},vm).map(m=>m.name).join();
L[0].groups=["g1"];assert.strictEqual(names({group:"g1"}),"b-win");assert.strictEqual(names({group:"nope"}),"");
assert.strictEqual(nv("virtual"),"a-lin,c-lin");assert.strictEqual(nv("physical"),"b-win");assert.strictEqual(nv(""),"a-lin,b-win,c-lin");`
	cmd := exec.Command(node, "-e", js)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Overview auto-placement: saved spots win, new cards fill rows by kind without overlapping.
func TestOverviewPlaceJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	js := `const {ovAutoPlace}=require("./web/overview.js");const assert=require("assert");
const N=[{id:"h:1",kind:"host"},{id:"m:a",kind:"machine"},{id:"m:b",kind:"machine"},{id:"v:1",kind:"vm"}];
const p=ovAutoPlace(N,{"m:a":{x:500,y:7}});
assert.deepStrictEqual(p["m:a"],{x:500,y:7});assert.notDeepStrictEqual(p["m:b"],p["h:1"]);assert.ok(p["v:1"].y>p["m:b"].y);`
	if out, err := exec.Command(node, "-e", js).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Overview summary: counts come from the node list alone, and a new card shows up as unplaced.
func TestOverviewSummaryJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	js := `const {ovMetrics,ovSummary}=require("./web/overview.js");const assert=require("assert");const now=1e9,G=1073741824;
const mk=(id,m)=>({id,kind:"machine",name:id,status:m.online?"ok":"bad",m,mx:null});
const a=mk("m:a",{online:true,stats:{cpu:40,memUsed:G,memTotal:4*G,disks:[{used:95,total:100}]},patches:{pending:3,security:1},backupMax:24,veeam:{job:"j",result:"Success",level:"ok",newest:now-7200}});
const b=mk("m:b",{online:false});
const run=L=>{L.forEach(n=>n.mx=ovMetrics(n,now));return ovSummary(L,now,{"m:a":{x:0,y:0}});};
let S=run([a,b]);
assert.deepStrictEqual([S.machines.on,S.machines.off,S.upd.n,S.upd.sec,S.bk.ok,S.bk.oldest],[1,1,1,1,1,7200]);
assert.strictEqual(S.attention[0].sev,"bad");assert.strictEqual(S.attention.length,3);assert.deepStrictEqual(S.unplaced.map(n=>n.id),["m:b"]);
S=run([a,b,mk("m:c",{online:true,stats:{cpu:10,memUsed:0,memTotal:G,disks:[]}})]);
assert.strictEqual(S.machines.on,2);assert.strictEqual(S.unplaced.length,2);
const G2=1e12,nas=(vh,u)=>{const n={id:"s:x",kind:"storage",name:"NAS-1",c:{host:"nas.example.org"},d:{pools:[{name:"Pool 1",health:vh,used:u,total:G2}],volumes:[{name:"volume_1",health:"ok",used:u,total:G2}],disks:[]},status:"ok"};n.mx=ovMetrics(n,now);return n;};
let N=nas("ok",6e11);assert.strictEqual(N.mx.issues.length,0);assert.strictEqual(Math.round(N.mx.bars[0][1]),60);
S=ovSummary([N],now,null);assert.deepStrictEqual([S.st.n,S.st.used,S.st.total,S.machines.on],[1,6e11,G2,0]);
N=nas("warn",9.5e11);assert.deepStrictEqual(N.mx.issues.map(i=>i.sev).sort(),["bad","warn"]);
b.m.oftenOff=true;S=run([a,b]);
assert.deepStrictEqual([S.machines.off,S.machines.rest,S.attention.length],[0,1,2]);`
	if out, err := exec.Command(node, "-e", js).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestNetworkNodeMetrics(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	js := `const {ovMetrics,ovSummary}=require("./web/overview.js");const assert=require("assert");
const n={id:"n:x",kind:"network",name:"Router",c:{host:"192.0.2.1"},status:"ok",d:{devices:[{name:"Sw",state:"offline",health:"bad",detail:"offline"}],wan:[{name:"WAN",up:false}]}};
n.mx=ovMetrics(n,1e9);assert.strictEqual(n.mx.issues.length,2);
const S=ovSummary([n],1e9,null);assert.strictEqual(S.nw,1);assert.strictEqual(S.machines.on+S.machines.off,0);`
	cmd := exec.Command("node", "-e", js)
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
