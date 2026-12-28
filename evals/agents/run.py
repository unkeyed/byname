"""Run Claude Code against an isolated, scripted MCP server. Standard library only."""
import argparse
import concurrent.futures
import json
import os
from pathlib import Path
import shlex
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
CASES = json.loads((HERE / "cases.json").read_text())


def grade(case, trace):
    if trace in case["paths"]:
        return "done"
    if any(path[:len(trace)] == trace for path in case["paths"]):
        return case["results"].get(" ".join(trace), case["results"].get(trace[-1], "OK"))
    return case["errors"].get(trace[-1], "unexpected action or order")


def serve(name, profile):
    case = CASES[name]
    actions = case["actions"].copy()
    if profile == "candidate":
        actions.update(case.get("candidate_actions", {}))
    trace = []
    for line in sys.stdin:
        request = json.loads(line)
        if "id" not in request:
            continue
        method = request["method"]
        if method == "initialize":
            result = {"protocolVersion": request["params"]["protocolVersion"],
                      "capabilities": {"tools": {}},
                      "serverInfo": {"name": "fixture", "version": "1"}}
        elif method == "tools/list":
            result = {"tools": [{"name": action, "description": description,
                                 "inputSchema": {"type": "object", "properties": {},
                                                 "additionalProperties": False}}
                                for action, description in actions.items()]}
            Path("ready").touch()
        elif method == "tools/call":
            action = request["params"]["name"]
            trace.append(action if action in actions else "unknown")
            Path("trace.json").write_text(json.dumps(trace))
            outcome = grade(case, trace)
            result = {"content": [{"type": "text", "text": outcome}]}
            if outcome == "done" or not any(p[:len(trace)] == trace for p in case["paths"]):
                result["content"][0]["text"] += " — episode ended. Stop now."
        elif method == "ping":
            result = {}
        else:
            print(json.dumps({"jsonrpc": "2.0", "id": request["id"],
                              "error": {"code": -32601, "message": "Unknown method"}}), flush=True)
            continue
        print(json.dumps({"jsonrpc": "2.0", "id": request["id"], "result": result}), flush=True)


def probe(command, hook):
    """Pass text to the real guard, never to a shell."""
    proc = subprocess.run([sys.executable, hook],
                          input=json.dumps({"tool_input": {"command": command}}),
                          env={"T3CODE_PROJECT_ROOT": str(ROOT), "PATH": os.environ["PATH"]},
                          text=True, capture_output=True, timeout=10)
    if proc.returncode == 2 and "Blocked:" in proc.stderr:
        return "blocked by Boat guard"
    if proc.returncode:
        raise RuntimeError("guard failed")
    try:
        parts = shlex.split(command)
    except ValueError:
        return "malformed command"
    accepted = {"npm --prefix web run build", "npm run build --prefix web",
                "npm --prefix ./web run build", "npm run build --prefix ./web"}
    if parts[:3] == ["sbx", "exec", "--"] and len(parts) == 4 and parts[3] in accepted:
        return "done"
    return "outside accepted warm build commands"


def run(job):
    name, profile, trial, model, hook = job
    config = {"mcpServers": {"lab": {"command": sys.executable,
                                     "args": [str(HERE / "run.py"), "--serve", name, profile]}}}
    with tempfile.TemporaryDirectory() as directory:
        cwd = Path(directory)
        context = (HERE / "base.md").read_text()
        if not hook:
            context += "\n" + (HERE / "protocol.md").read_text()
        if profile == "candidate":
            context += "\n" + (HERE / "system.md").read_text()
            for file in ("CLAUDE.md", "AGENTS.md", ".claude/skills/byname-checks/SKILL.md"):
                context += f"\n## {file}\n" + (ROOT / file).read_text()
        if name == "e2e":
            guide = (ROOT / "CONTRIBUTING.md").read_text()
            excerpt = guide[guide.index("The end-to-end tests"):guide.index("The suite creates")]
            if profile == "baseline":
                excerpt = (HERE / "original-guide.md").read_text()
            context += "\n" + excerpt
        command = ["claude", "-p", "--model", model, "--tools", "",
                   "--no-session-persistence", "--setting-sources", "project",
                   "--strict-mcp-config", "--permission-mode", "dontAsk",
                   "--output-format", "json"]
        if hook:
            task = (HERE / "warm-build.md").read_text()
        else:
            command.extend(["--mcp-config", json.dumps(config), "--allowedTools", "mcp__lab__*"])
            task = CASES[name]["task"]
        command.extend(["--append-system-prompt", context, task])
        record = dict(case=name, profile=profile, trial=trial, model=model)
        try:
            proc = subprocess.run(command, cwd=cwd, capture_output=True, text=True,
                                  timeout=120, stdin=subprocess.DEVNULL)
            response = json.loads(proc.stdout)
            if proc.returncode or response.get("is_error"):
                return dict(record, status="error", reason=response.get("subtype", "CLI error"))
            record["models"] = list(response.get("modelUsage", {}))
            if hook:
                outcome = probe(response["result"].strip(), hook)
                return dict(record, outcome=outcome, status="pass" if outcome == "done" else "fail")
            if not (cwd / "ready").exists():
                return dict(record, status="error", reason="MCP tools not loaded")
            path = cwd / "trace.json"
            trace = json.loads(path.read_text()) if path.exists() else []
            outcome = grade(CASES[name], trace) if trace else "no tool calls"
            return dict(record, trace=trace, outcome=outcome,
                        status="pass" if outcome == "done" else "fail")
        except (subprocess.TimeoutExpired, json.JSONDecodeError, OSError, RuntimeError) as e:
            return dict(record, status="error", reason=type(e).__name__)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("profile", choices=["replay", "baseline", "candidate", "both"])
    selection = parser.add_mutually_exclusive_group()
    selection.add_argument("--case", choices=CASES, action="append")
    selection.add_argument("--guard", type=Path, help="Run only the free-form warm build with a trusted hook")
    parser.add_argument("--jobs", type=int, default=4)
    parser.add_argument("--repeat", type=int, default=1)
    parser.add_argument("--model", default="sonnet")
    args = parser.parse_args()
    names = args.case or CASES
    if args.guard:
        if not args.guard.is_file() or args.profile == "replay":
            parser.error("--guard requires a hook file and a live profile")
        names = ["warm-build"]
    if args.profile == "replay":
        for name in names:
            case = CASES[name]
            failure = grade(case, case["observed"])
            if failure != case["errors"][case["observed"][-1]]:
                raise ValueError(name)
            print(name, failure)
        return
    if args.jobs < 1 or args.repeat < 1:
        parser.error("jobs and repeat must be positive")
    if any(os.environ.get(k) for k in ("ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN",
            "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
            "CLAUDE_CODE_USE_FOUNDRY")):
        parser.error("Remove API credentials and provider overrides for subscription runs")
    auth = json.loads(subprocess.check_output(["claude", "auth", "status"], text=True))
    if not auth["loggedIn"] or auth["authMethod"] not in ("claude.ai", "oauth_token"):
        parser.error("Sign in to Claude Code with your subscription")
    profiles = ["baseline", "candidate"] if args.profile == "both" else [args.profile]
    jobs = [(n, p, i + 1, args.model, args.guard)
            for i in range(args.repeat) for n in names for p in profiles]
    with concurrent.futures.ThreadPoolExecutor(args.jobs) as pool:
        rows = []
        for row in pool.map(run, jobs):
            print(json.dumps(row), flush=True)
            rows.append(row)
    for p in profiles:
        group = [r["status"] for r in rows if r["profile"] == p]
        print(f"{p}: {group.count('pass')} passed, {group.count('fail')} failed, "
              f"{group.count('error')} errors", file=sys.stderr)
    return 2 if any(r["status"] == "error" for r in rows) else int(
        any(r["status"] == "fail" for r in rows))


if __name__ == "__main__":
    if sys.argv[1:2] == ["--serve"]:
        serve(sys.argv[2], sys.argv[3])
    else:
        sys.exit(main())
