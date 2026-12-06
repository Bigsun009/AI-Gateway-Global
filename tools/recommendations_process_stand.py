"""Offline integration of approved recommendation tools with actual DevKit process."""
import json, pathlib, subprocess, sys, tempfile
exe=pathlib.Path(sys.argv[1]).resolve()
def call(args):return json.loads(subprocess.check_output([str(exe),*args],timeout=30))
with tempfile.TemporaryDirectory() as t:
 p=pathlib.Path(t)/"Проект";p.mkdir()
 (p/"go.mod").write_text("module example\nrequire github.com/cockroachdb/pebble v1.1.0\nrequire github.com/RoaringBitmap/roaring/v2 v2.0.0\n")
 report=call(["analyze",str(p)])
 assert report["selected_profile"]=="go-indexed"
 assert {"pebble","roaring"} <= {x["id"] for x in report["required_packs"]}
 assert any(x["id"]=="pebble-roaring" for x in report["recommendations"])
 req=[dict(jsonrpc="2.0",id=1,method="initialize",params={"protocolVersion":"2025-06-18"}),dict(jsonrpc="2.0",method="notifications/initialized"),dict(jsonrpc="2.0",id=2,method="tools/list"),dict(jsonrpc="2.0",id=3,method="tools/call",params={"name":"devkit_recommendations","arguments":{}}),dict(jsonrpc="2.0",id=4,method="tools/call",params={"name":"devkit_research_status","arguments":{}})]
 out=subprocess.run([str(exe),"mcp-project",str(p)],input="".join(json.dumps(x)+"\n" for x in req),capture_output=True,text=True,timeout=30,check=True)
 a=[json.loads(line) for line in out.stdout.splitlines()]
 assert len(a)==4 and "instructions" in a[0]["result"]
 assert {"devkit_recommendations","devkit_research_status"} <= {x["name"] for x in a[1]["result"]["tools"]}
 assert any(x["id"]=="pebble-roaring" for x in json.loads(a[2]["result"]["content"][0]["text"])["report"])
 s=json.loads(a[3]["result"]["content"][0]["text"])["report"]
 assert s["enabled"] is False and all(x["state"]=="not_fetched" for x in s["feeds"])
 assert "publications" not in s["feeds"][0]
 # Explicit analysis config must never enable build, even with go.mod.
 cfg=call(["mcp-analyze-config",str(p)])
 assert cfg["mcpServers"]["ai-devkit"]["args"]==["mcp-project",str(p)]
 explicit=[req[0],req[1],req[2],dict(jsonrpc="2.0",id=5,method="tools/call",params={"name":"devkit_profile_advice","arguments":{"profile":"go-indexed"}}),dict(jsonrpc="2.0",id=6,method="tools/call",params={"name":"devkit_profile_advice","arguments":{"profile":"go-indexed","path":"secret"}})]
 out=subprocess.run([str(exe),"mcp"],input="".join(json.dumps(x)+"\n" for x in explicit),capture_output=True,text=True,timeout=30,check=True)
 a=[json.loads(line) for line in out.stdout.splitlines()]
 assert "devkit_profile_advice" in {x["name"] for x in a[1]["result"]["tools"]}
 assert "devkit_go_build" not in {x["name"] for x in a[1]["result"]["tools"]}
 assert any(x["id"]=="pebble-roaring" for x in json.loads(a[2]["result"]["content"][0]["text"])["report"])
 assert a[3]["error"]["code"]==-32602
print("RECOMMENDATIONS REAL MCP / PROFILE / EXPLICIT READ-ONLY / OFFLINE DEFAULT PASS")

# Newly approved languages and Flask remain read-only profile recommendations.
for filename, body, profile, advice in [
 ("Программа.csproj", '<Project Sdk="Microsoft.NET.Sdk"/>', "dotnet-project", "dotnet-lts"),
 ("Web.csproj", '<Project Sdk="Microsoft.NET.Sdk.Web"/>', "dotnet-web", "dotnet-lts"),
 ("UI.csproj", '<Project><PropertyGroup><UseWPF>true</UseWPF></PropertyGroup></Project>', "dotnet-gui", "dotnet-lts"),
 ("Tool.ps1", 'throw "must not execute"', "powershell", "powershell-controlled"),
 ("requirements.txt", 'Flask==3.1.3', "python-flask", "flask-wsgi"),
]:
 with tempfile.TemporaryDirectory() as t:
  p=pathlib.Path(t);(p/filename).write_text(body,encoding="utf-8")
  a=call(["analyze",str(p)]);assert a["selected_profile"]==profile and any(x["id"]==advice for x in a["recommendations"]),a
  requests=[req[0],req[1],dict(jsonrpc="2.0",id=7,method="tools/call",params={"name":"devkit_profile_advice","arguments":{"profile":profile}})]
  out=subprocess.run([str(exe),"mcp"],input="".join(json.dumps(x)+"\n" for x in requests),capture_output=True,text=True,timeout=30,check=True)
  a=[json.loads(line) for line in out.stdout.splitlines()];assert any(x["id"]==advice for x in json.loads(a[1]["result"]["content"][0]["text"])["report"])
print("DOTNET / CSHARP / POWERSHELL / FLASK ANALYSIS AND MCP ADVICE PASS")
