"""Run the Gateway CLI against a disposable loopback MCP server."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Fixture(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        if self.headers.get("Authorization") != "Bearer process-fixture":
            self.send_error(401)
            return
        msg = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        method = msg["method"]
        if method == "notifications/initialized":
            self.send_response(202)
            self.end_headers()
            return

        if method == "initialize":
            result = {
                "protocolVersion": "2025-11-25",
                "serverInfo": {"name": "Gateway process fixture", "version": "1"},
                "capabilities": {"tools": {}},
            }
        elif method == "tools/list":
            result = {"tools": [{
                "name": "read_fixture",
                "inputSchema": {"type": "object"},
            }]}
        elif method == "tools/call" and msg["params"]["name"] == "read_fixture":
            key = msg["params"]["arguments"]["key"]
            result = {
                "content": [{"type": "text", "text": "fixture-value"}],
                "isError": key != "test",
            }
        else:
            self.send_error(400)
            return
        body = json.dumps({"jsonrpc": "2.0", "id": msg["id"], "result": result}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def main():
    if len(sys.argv) != 2:
        raise SystemExit("Usage: python tools/mcp_client_process_stand.py PATH_TO_GATEWAY")
    exe = str(Path(sys.argv[1]).resolve(strict=True))
    env = dict(os.environ, AI_GATEWAY_MCP_TOKEN="process-fixture")
    with ThreadingHTTPServer(("127.0.0.1", 0), Fixture) as server:
        worker = threading.Thread(target=server.serve_forever)
        worker.start()
        try:
            url = f"http://127.0.0.1:{server.server_port}/mcp"
            with tempfile.TemporaryDirectory() as directory:
                args = Path(directory) / "args.json"
                args.write_text('{"key":"test"}', encoding="utf-8")
                cmd = [exe, "mcp-client"]
                listed = subprocess.run(
                    [*cmd, "list", url], env=env, capture_output=True, check=True, timeout=25
                )
                assert json.loads(listed.stdout)["tools"][0]["name"] == "read_fixture"
                call = [*cmd, "call", url, "read_fixture", str(args)]
                called = subprocess.run(call, env=env, capture_output=True, check=True, timeout=25)
                assert json.loads(called.stdout)["content"][0]["text"] == "fixture-value"
                args.write_text('{"key":"other"}', encoding="utf-8")
                failed = subprocess.run(call, env=env, capture_output=True, timeout=25)
                assert failed.returncode == 1 and json.loads(failed.stdout)["isError"] is True
                unknown = subprocess.run(
                    [*cmd, "call", url, "unlisted", str(args)],
                    env=env, capture_output=True, timeout=25,
                )
                assert unknown.returncode == 1 and b"was not advertised" in unknown.stderr
        finally:
            server.shutdown()
            worker.join()
    print("MCP CLIENT PROCESS INTEGRATION PASS")


if __name__ == "__main__":
    main()
