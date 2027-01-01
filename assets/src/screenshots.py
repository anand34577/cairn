"""Takes the pictures of the page for the README and the wiki.

Runs the real program in a temporary folder with an invented pottery studio.
A small scripted service gives the AI's answers, so the pictures cost nothing
and look the same every time. Everything else, such as files, steps, proof and
approvals, is done by Cairn itself.

    pip install playwright
    go build -o cairn.exe ./cmd/cairn
    python assets/src/screenshots.py
"""
import json, os, pathlib, re, shutil, sqlite3, subprocess, sys, tempfile, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from playwright.sync_api import sync_playwright

ROOT = pathlib.Path(__file__).resolve().parents[2]
OUT = ROOT / "assets" / "src" / "raw"
PORT, AI = 8796, 8797
TMP = pathlib.Path(tempfile.mkdtemp(prefix="studio"))
WIN = os.name == "nt"
DISK = TMP / "disk"
(DISK / "Studio").mkdir(parents=True)
if WIN:  # a short drive letter keeps this computer's folder names out of the pictures
    subprocess.run(["subst", "S:", str(DISK)], check=True)
STUDIO = "S:\\Studio" if WIN else str(DISK / "Studio")

INVOICES = """number,customer,amount,sent,due,paid
2231,Juniper & Hale,1284.00,2026-11-02,2026-12-02,2026-11-27
2236,Brightline Interiors,2615.50,2026-11-09,2026-12-09,
2240,Casa Ferreira,418.75,2026-11-16,2026-12-16,
2244,Northgate Roasters,936.20,2026-11-24,2026-12-24,
2249,Tomas Ortega,162.00,2026-12-05,2027-01-04,
2252,Juniper & Hale,1847.30,2026-12-14,2027-01-13,
"""
FILES = {
    "Invoices 2026.csv": INVOICES,
    "Lease.txt": "Lease of the workshop at 14 Mill Lane. Rent 1,150 a month, due on the 3rd. Ends 31 August 2027. Notice: four months, in writing.",
    "Suppliers.csv": "supplier,clay,price per kg,delivery days\nKestrel Clays,Stoneware,1.34,4\nHalden Minerals,Stoneware,1.19,9\nOld Quay Pottery Supply,Stoneware,1.42,2\n",
    "Photos/IMG_4127.jpg": "a", "Photos/IMG_4131.jpg": "b", "Photos/IMG_4150.jpg": "c",
}
for name, text in FILES.items():
    p = DISK / "Studio" / name
    p.parent.mkdir(exist_ok=True)
    p.write_text(text, encoding="utf8")

at = lambda n: f"{STUDIO}{os.sep}{n.replace('/', os.sep)}"
LATE = "number,customer,amount,due,days late\n2236,Brightline Interiors,2615.50,2026-12-09,23\n2240,Casa Ferreira,418.75,2026-12-16,16\n2244,Northgate Roasters,936.20,2026-12-24,8\nTotal,,=SUM(C2:C4),,\n"
PLANS = {
    "Which invoices": [
        ("The studio folder should hold the invoices. I'll look there first.", ("file__list", {"folder": STUDIO})),
        ("One file covers the whole year. I need the rows without a payment date.", ("file__read", {"path": at("Invoices 2026.csv")})),
        ("Three are past their due date, two are open but not due yet. The late ones go into the spreadsheet with a total.", ("file__write", {"path": at("Late invoices.xlsx"), "text": LATE})),
        ("", "Three invoices are late, together **3,970.45**.\n\n| Invoice | Customer | Amount | Late by |\n| --- | --- | --- | --- |\n| 2236 | Brightline Interiors | 2,615.50 | 23 days |\n| 2240 | Casa Ferreira | 418.75 | 16 days |\n| 2244 | Northgate Roasters | 936.20 | 8 days |\n\nInvoices 2249 and 2252 are open too, but not due yet. I saved the late ones in **Late invoices.xlsx** in your Studio folder."),
    ],
    "Every Friday": [
        ("This should repeat, so it needs a job. A job needs a yes.", ("job__add", {"name": "Late invoices", "rule": "0 16 * * 5", "request": "Check Invoices 2026.csv for invoices that became late this week and tell me the customer, the amount and how late each one is."})),
        ("", "Done."),
    ],
    "Rename the kiln": [("", ("file__move", {"moves": [{"from": at(f"Photos/IMG_{a}.jpg"), "to": at(f"Photos/{b}.jpg")} for a, b in (("4127", "2026-12-11 glaze test"), ("4131", "2026-12-11 kiln shelf"), ("4150", "2026-12-19 celadon bowls"))]})), ("", "All three photos are renamed.")],
    "Compare the three": [("", ("file__read", {"path": at("Suppliers.csv")})), ("", "Halden Minerals is cheapest at 1.19 per kg but needs nine days.")],
    "When does our lease": [("", ("file__read", {"path": at("Lease.txt")})), ("", "On 31 August 2027. Give notice by 30 April.")],
    "Draft the January": [("", ("file__write", {"path": at("January newsletter.docx"), "text": "# A new year at the wheel\n\nThe celadon bowls are back, and the Saturday class has two free places."})), ("", "The draft is in January newsletter.docx.")],
    "Read the delivery": [("", ("file__read", {"path": at("Delivery note 88.pdf")})), ("", "I could not find a delivery note with the number 88 in your Studio folder.")],
}


class Service(BaseHTTPRequestHandler):
    def log_message(self, *_): pass

    def do_GET(self):
        self.send_response(404); self.end_headers()

    def do_POST(self):
        q = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        said = [m for m in q["messages"] if m["role"] == "user"][-1]["content"]
        said = said if isinstance(said, str) else " ".join(x.get("text", "picture") for x in said)
        rounds = 0
        for m in reversed(q["messages"]):
            if m["role"] == "user": break
            rounds += m["role"] == "assistant"
        plan = next((p for k, p in PLANS.items() if k in said), None)
        pace = 0.05
        if plan: thought, act = plan[min(rounds, len(plan) - 1)]
        elif "save_number" in said: thought, act = "", ("save_number", {"number": 42})
        elif "colour" in said: thought, act = "", "Red"
        elif "17 times" in said: thought, act = ("Seventeen times 23." if q.get("reasoning_effort") != "none" else ""), "391"
        else: thought, act, pace = "", "one, two, three, four", 0
        self.send_response(200); self.send_header("Content-Type", "text/event-stream"); self.end_headers()

        def give(delta, **more):
            self.wfile.write(("data: " + json.dumps({"choices": [{"delta": delta, **more}]}) + "\n\n").encode()); self.wfile.flush()
        for w in re.findall(r"\S+\s*", thought):
            give({"reasoning_content": w}); time.sleep(pace)
        if isinstance(act, str):
            for w in re.findall(r"\S+\s*", act):
                give({"content": w}); time.sleep(pace / 4)
        else:
            time.sleep(pace * 8)
            give({"tool_calls": [{"index": 0, "id": f"c{rounds}", "function": {"name": act[0], "arguments": json.dumps(act[1])}}]})
        give({}, finish_reason="stop" if isinstance(act, str) else "tool_calls")
        size = len(json.dumps(q["messages"])) // 4 + 2400
        self.wfile.write(("data: " + json.dumps({"choices": [], "usage": {"prompt_tokens": size, "completion_tokens": len(json.dumps(act)) // 3 + 40}}) + "\n\ndata: [DONE]\n\n").encode())


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    threading.Thread(target=ThreadingHTTPServer(("127.0.0.1", AI), Service).serve_forever, daemon=True).start()
    home = TMP / "home"
    home.mkdir()
    (home / "cairn.yaml").write_text(f"""helper: {{ name: Cairn, currency: USD }}
models:
  main: {{ type: openai-style, model: qwen3-32b, url: "http://127.0.0.1:{AI}/v1", price: {{ input: 0.6, output: 1.8 }} }}
use: {{ tasks: main }}
limits: {{ month: 20, task: 0.5 }}
channels: {{ web: {{ listen: "127.0.0.1:{PORT}" }} }}
""", encoding="utf8")
    env = {**os.environ, "CAIRN_HOME": str(home), "CAIRN_NO_BROWSER": "1"}

    def start():
        p = subprocess.Popen([str(ROOT / ("cairn.exe" if WIN else "cairn")), "serve"], env=env, stdout=subprocess.PIPE, text=True, encoding="utf8")
        for line in p.stdout:
            if m := re.search(r"http:\S+#sign-in=\S+", line): return p, m[0]
        raise SystemExit("Cairn did not start")
    cairn, link = start()
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch(channel="chrome")

            def view(**more):
                return browser.new_context(viewport={"width": 1280, "height": 800}, device_scale_factor=2, locale="en-GB", **more)
            ctx = view()
            page = ctx.new_page()
            page.goto(link)
            page.get_by_label("Your message").wait_for()

            def api(method, path, body=None):
                return page.evaluate("""async ([m, p, b]) => {
                  const s = await (await fetch('/api/v1/session')).json()
                  const r = await fetch('/api/v1' + p, {method: m, headers: {'Content-Type': 'application/json', 'X-Cairn-Token': s.token}, body: b === null || m === 'GET' ? undefined : JSON.stringify(b)})
                  if (!r.ok) throw new Error(p + ' ' + await r.text())
                  return r.json().catch(() => null) }""", [method, path, body])
            api("PATCH", "/me", {"name": "Maya", "language": "en", "time_zone": ""})
            api("POST", "/folders", {"path": STUDIO, "can_change": True})
            print("test", api("POST", "/models/main/test", {}))
            for a in ({"name": "Ledger", "about": "Invoices, payments and what is due", "soul": "Exact and friendly.", "work": "Check amounts twice.", "abilities": ["file.*", "memory.*", "job.add"]},
                      {"name": "Quill", "about": "Newsletters, product texts and replies", "soul": "Warm, short sentences.", "work": "", "abilities": ["file.*", "memory.find"]}):
                api("POST", "/agents", a)
            agents = {a["name"]: a["id"] for a in api("GET", "/agents")}
            ready = {f["name"]: f for f in api("GET", "/skills/ready")}
            api("POST", "/skills", {"name": "late-invoices", "about": "Finds late invoices and lists them with the days they are late. Use when I ask who still has to pay.", "body": "1. Read the invoice file of the year.\n2. Keep rows without a payment date.\n3. Put the late ones in a spreadsheet with a total.\n4. Name the open ones that are not due yet in one sentence.", "everyone": False, "agents": [agents["Ledger"], agents["Cairn"]]})
            for n in ("weekly-review", "reply-to-mail"):
                api("POST", "/skills", {k: ready[n][k] for k in ("name", "about", "body", "use")})

            ids = []
            for words in ("Read the delivery note 88 and check the amounts", "When does our lease end, and when must we give notice?", "Compare the three clay suppliers", "Rename the kiln photos by date", "Draft the January newsletter"):
                chat = api("POST", "/chats", {"agent": agents["Quill" if "Draft" in words else "Cairn"]})
                ids.append(api("POST", f"/chats/{chat['id']}/messages", {"text": words})["task"]["id"])
            for _ in range(100):
                if all(api("GET", f"/tasks/{i}")["task"]["state"] == "finished" for i in ids): break
                time.sleep(0.2)

            def ask(words, done):
                page.goto(f"http://127.0.0.1:{PORT}/new/{agents['Ledger']}")
                page.get_by_label("Your message").fill(words)
                page.keyboard.press("Enter")
                done()
            ask("Every Friday at 16:00, check for new late invoices and tell me", lambda: page.get_by_role("button", name="No", exact=True).wait_for())
            page.wait_for_timeout(500)
            page.screenshot(path=OUT / "approval.png")

            ask("Which invoices are still open? Put the late ones in a spreadsheet.", lambda: page.get_by_role("button", name="Answer again").wait_for(timeout=60000))
            page.get_by_text("How it was done").click()
            page.wait_for_timeout(400)
            page.locator("main").evaluate("m => m.scrollTo(0, 0)")
            page.screenshot(path=OUT / "chat.png")
            page.get_by_role("link", name="What happened").click()
            page.get_by_role("heading", name="Steps").wait_for()
            page.wait_for_timeout(300)
            page.get_by_role("heading", name="Steps").evaluate("h => h.scrollIntoView()")
            page.screenshot(path=OUT / "story.png")
            page.goto(f"http://127.0.0.1:{PORT}/skills")
            page.get_by_role("heading", name="weekly-review").wait_for()
            page.screenshot(path=OUT / "skills.png")
            page.goto(f"http://127.0.0.1:{PORT}/tools")
            page.get_by_role("heading", name="Write a file").wait_for()
            page.screenshot(path=OUT / "abilities.png")

            # Spread the finished tasks over the last day, as in a real week.
            state = ctx.storage_state()
            cairn.terminate(); cairn.wait()
            db = sqlite3.connect(home / "cairn.db")
            now = int(time.time() * 1000)
            for i, (ago, lasted) in zip(ids, ((1610, 9_400), (1302, 6_200), (221, 11_800), (134, 4_700), (48, 17_300))):
                t = now - ago * 60_000
                db.execute("UPDATE tasks SET created_at=?, updated_at=?, finished_at=? WHERE id=?", (t, t + lasted, t + lasted, i))
            db.commit(); db.close()
            cairn, _ = start()
            ctx = view(storage_state=state)
            page = ctx.new_page()
            page.goto(f"http://127.0.0.1:{PORT}/today")
            page.get_by_text("Compare the three clay suppliers").first.wait_for()
            page.wait_for_timeout(400)
            page.screenshot(path=OUT / "today.png")
            page.get_by_role("link", name="History").click()
            page.get_by_text("Draft the January newsletter").first.wait_for()
            page.wait_for_timeout(300)
            page.screenshot(path=OUT / "history.png")
            browser.close()
    finally:
        cairn.terminate(); cairn.wait()
        if WIN: subprocess.run(["subst", "S:", "/D"])
        shutil.rmtree(TMP, ignore_errors=True)


main()
