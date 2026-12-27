"""Local blind review. Never serves originals, the answer key or arbitrary files."""

import json
import secrets
import re
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from corpus import ROOT, HERE, save


def validate(review, queue, complete=False):
    if review["version"] != queue["version"] or not re.fullmatch(
        "[A-Za-z0-9_-]{1,40}", review["reviewer"]
    ):
        raise ValueError("wrong review")
    answers = review["answers"]
    if not isinstance(answers, dict) or not set(answers) <= set(x["token"] for x in queue["items"]):
        raise ValueError("unknown case")
    for item in queue["items"]:
        a = answers.get(item["token"])
        if item["token"] not in answers:
            continue
        if not isinstance(a, dict) or type(a.get("done", False)) is not bool:
            raise ValueError("invalid answer")
        if (
            a["hashes"] != item["hashes"]
            or not isinstance(a["seconds"], (float, int))
            or not 0 <= a["seconds"] <= 1e7
        ):
            raise ValueError("bad binding")
        if a.get("done"):
            grades = a["grades"]
            if a["decision"] not in ("rated", "unknown", "inspect") or len(grades) != len(
                item["options"]
            ):
                raise ValueError("invalid decision")
            if a["decision"] != "rated" and (any(grades) or a.get("best") is not None):
                raise ValueError("contradictory decision")
            if a["decision"] == "rated":
                # Zero is the explicit "None useful" shortcut. Individual
                # unknowns (5) are distinct from a document-wide unknown.
                if not all(type(g) == int and 0 <= g <= 5 for g in grades) or (
                    0 in grades and any(grades)
                ):
                    raise ValueError("incomplete")
                if a.get("best") is not None and (
                    type(a["best"]) != int
                    or a["best"] not in range(len(grades))
                    or grades[a["best"]] not in (3, 4)
                ):
                    raise ValueError("invalid preference")
    if complete:
        if not isinstance(review.get("final"), str) or not review.get("final"):
            raise ValueError("missing timestamp")
        count = review["count"]
        if (
            count not in (30, 60, 80)
            or len(answers) != min(count, len(queue["items"]))
            or not all(answers.get(i["token"], {}).get("done") for i in queue["items"][:count])
        ):
            raise ValueError("missing answers")


def unfinished(directory, queue):
    """Select a single draft without printing the alias or opening a new session."""
    files = [p for p in directory.glob("*.json") if not p.name.endswith(".export.json")]
    if len(files) != 1 or list(directory.glob("*.export.json")):
        raise ValueError("resume requires one unfinished session")
    state = json.loads(files[0].read_text())
    if state["count"] not in (30, 60, 80):
        raise ValueError("invalid queue length")
    validate(state, dict(queue, items=queue["items"][: state["count"]]))
    if state.get("final") or files[0].stem != state["reviewer"]:
        raise ValueError("session already final or mismatched")
    return state["reviewer"], state["count"]


def serve(reviewer, count, port=8765):
    queue = json.loads((ROOT / "queue.json").read_text())
    resume = reviewer == "--resume"
    if resume:
        reviewer, count = unfinished(ROOT / queue["version"], queue)
    if not re.fullmatch("[A-Za-z0-9_-]{1,40}", reviewer) or count not in (30, 60, 80):
        raise ValueError("use reviewer ID and 30, 60 or 80")
    queue["items"] = queue["items"][:count]
    if not queue["items"]:
        raise ValueError("empty queue")
    directory = ROOT / queue["version"]
    directory.mkdir(exist_ok=True)
    path = directory / (reviewer + ".json")
    secret = "/" + secrets.token_urlsafe()
    address = "127.0.0.1:" + str(port)
    origin = "http://" + address
    html = (HERE / "review.html").read_bytes()
    state = dict(
        count=count, reviewer=reviewer, version=queue["version"], answers={}, index=0, size=17
    )

    class Local(BaseHTTPRequestHandler):
        def setup(self):
            self.request.settimeout(10)
            super().setup()

        def log_message(self, *args):
            pass

        def reply(self, data, status=200, mime="application/json"):
            self.send_response(status)
            self.send_header("Content-Type", mime)
            self.send_header("Cache-Control", "no-store")
            self.send_header("Referrer-Policy", "no-referrer")
            self.send_header("X-Content-Type-Options", "nosniff")
            self.send_header(
                "Content-Security-Policy",
                "default-src 'none'; connect-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
            )
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self):
            if self.headers.get("Host") != address:
                return self.reply(b"", 403)
            if self.path == secret:
                return self.reply(html, 200, "text/html; charset=utf-8")
            if self.path == secret + "/data":
                saved = json.loads(path.read_text()) if path.exists() else state
                if resume and not saved.get("final"):
                    saved["index"] = next(
                        (
                            i
                            for i, x in enumerate(queue["items"])
                            if not saved["answers"].get(x["token"], {}).get("done")
                        ),
                        saved["index"],
                    )
                if saved["count"] > count:
                    return self.reply(b"", 409)
                if saved["count"] < count:
                    saved.update(
                        locked=(
                            saved["count"] if saved.pop("final", None) else saved.get("locked", 0)
                        ),
                        index=saved["count"],
                        count=count,
                    )
                return self.reply(json.dumps(dict(items=queue["items"], state=saved)).encode())
            self.reply(b"", 404)

        def do_POST(self):
            if (
                self.headers.get("Host") != address
                or self.headers.get("Origin") != origin
                or self.path != secret + "/save"
            ):
                return self.reply(b"", 403)
            try:
                n = int(self.headers["Content-Length"])
                if not 0 < n < 2000000:
                    raise ValueError()
                review = json.loads(self.rfile.read(n))
                if review["reviewer"] != reviewer or review["count"] != count:
                    raise ValueError()
                validate(review, queue, bool(review.get("final")))
                prior = json.loads(path.read_text()) if path.exists() else state
                review["locked"] = prior["count"] if prior.get("final") else prior.get("locked", 0)
                if review["locked"]:
                    # Expansion keeps the completed pilot locked.
                    prior_items = queue["items"][: review["locked"]]
                    for case in prior_items:
                        token = case["token"]
                        if review["answers"].get(token) != prior["answers"][token]:
                            return self.reply(b"", 409)
                if prior["count"] > count or (prior.get("final") and prior["count"] == count):
                    return self.reply(b"", 409)
                if review.get("final"):
                    save(directory / (reviewer + ".export.json"), review)
                save(path, review)
                self.reply(b"{}")
            except (KeyError, ValueError, TypeError, IndexError, AttributeError):
                self.reply(b"", 400)

    with HTTPServer(("127.0.0.1", port), Local) as server:
        server.timeout = 5
        print(origin + secret, flush=True)
        print("Autosave directory", directory, flush=True)
        server.serve_forever()


if __name__ == "__main__":
    serve(sys.argv[1], int(sys.argv[2]) if len(sys.argv) > 2 and sys.argv[2] != "--private" else 30)
