"""python -m unittest discover eval/desktop"""
import base64
import collections
import ctypes
import json
import pathlib
import sys
import tempfile
import unittest
from unittest import mock

import esegui_prove as p

try:
    from PIL import Image
except ImportError:
    Image = None


class FakeSidecar:
    def __init__(self, events):
        self.events, self.calls = collections.deque(events), []

    def call(self, method, params=None, timeout=30):
        self.calls.append((method, params))
        return {"sessionId": "s"}

    def event(self):
        if self.events:
            return self.events.popleft()
        p.time.sleep(0.01)
        return None


def talk(events, allow=False, timeout=1.5, quiet=0.1, approve=""):
    sidecar = FakeSidecar([{"type": "state", "state": "listening"}, *events])
    return p.converse(sidecar, {}, "ciao", allow, timeout, quiet, approve), [c[0] for c in sidecar.calls], sidecar.calls


class Conversation(unittest.TestCase):
    def test_ends_after_the_answer(self):
        outcome, methods, _ = talk([{"type": "output_text", "delta": "Ecco"}, {"type": "output_text", "text": "Ecco fatto", "final": True},
                                    {"type": "turn_end"}])
        self.assertEqual((outcome["end"], outcome["said"]), ("risposta conclusa", ["Ecco fatto"]))
        self.assertEqual(methods, ["live.start", "live.text", "live.stop"])

    def test_waits_for_a_running_action(self):
        outcome, _, _ = talk([{"type": "tool_call", "callId": "1"}, {"type": "turn_end"}], timeout=0.5)
        self.assertEqual(outcome["end"], "tempo scaduto")

    def test_done_closes_the_session(self):
        outcome, methods, _ = talk([{"type": "closed", "reason": "completed"}])
        self.assertEqual(outcome["end"], "dichiarata completata")
        self.assertNotIn("live.stop", methods)

    def test_answers_approvals_as_asked(self):
        for allow in (False, True):
            _, _, calls = talk([{"type": "approval_request", "requestId": "a"}, {"type": "closed", "reason": "completed"}], allow)
            self.assertIn(("confirm.response", {"requestId": "a", "allow": allow}), calls)

    def test_accepts_only_the_expected_approval(self):
        for reason, want in (("sensitive action: Alt+F4 requires confirmation", True), ("sensitive action: Win key", False)):
            _, _, calls = talk([{"type": "approval_request", "requestId": "a", "reason": reason},
                                {"type": "closed", "reason": "completed"}], approve="Alt\\+F4")
            self.assertIn(("confirm.response", {"requestId": "a", "allow": want}), calls)


def step(name, i, ok=True, error="", verdict=None, given=None):
    return [{"type": "tool_call", "toolCallId": i, "name": name, "input": given or {}},
            {"type": "tool_result", "toolCallId": i, "name": name, "ok": ok, "error": error, "verdict": verdict}]


class Analysis(unittest.TestCase):
    def judged(self, journal, ok, **more):
        result = {"checks": [{"ok": ok, "detail": ""}], "error": "", "end": "", "analysis": p.analyze(journal), **more}
        p.judge(result)
        return result["outcome"], " ".join(result["notes"])

    def test_false_done(self):
        journal = step("type", 1, False, "stale observation: x") + step("done", 2)
        outcome, notes = self.judged(journal, False)
        self.assertEqual(outcome, p.FAILED)
        self.assertIn("dichiarato di aver finito", notes)
        self.assertIn("1 × schermo cambiato", notes)

    def test_passed_with_difficulties(self):
        journal = step("click", 1, verdict={"kind": "contradicted"}) + step("click", 2)
        outcome, notes = self.judged(journal, True)
        self.assertEqual(outcome, p.PASSED)
        self.assertIn("1 azioni senza effetto", notes)
        self.assertIn("1 azioni ripetute", notes)

    def test_not_run(self):
        result = {"checks": [], "error": "auth: chiave non valida", "end": "", "analysis": p.analyze([])}
        p.judge(result)
        self.assertEqual((result["outcome"], result["notes"]), (p.NOT_RUN, ["auth: chiave non valida"]))


class Checks(unittest.TestCase):
    def test_files(self):
        with tempfile.TemporaryDirectory() as d:
            f = pathlib.Path(d, "a.txt")
            f.write_bytes("pane\r\ncaffè\r\n".encode("utf-8-sig"))
            for spec, want in (({"lines": ["pane", "caffè"]}, True), ({"lines": ["pane"]}, False), ({"contains": ["caffè"]}, True),
                               ({"contains": ["tè verde"]}, False), ({"exists": False}, False)):
                self.assertEqual(p.check({"kind": "file", "path": str(f), **spec}, [], [], [])[0], want, spec)
            self.assertTrue(p.check({"kind": "file", "path": str(f) + "x", "exists": False}, [], [], [])[0])
            self.assertTrue(p.check({"kind": "folder", "path": d}, [], [], [])[0])

    def test_reply_and_actions(self):
        ram = p.fill({"kind": "reply", "regex": "(^|\\D){ram_gb}([.,]0)?\\s*(gb|giga)"}, {"ram_gb": "32"})
        self.assertTrue(p.check(ram, [], ["Hai 32,0 GB di RAM"], [])[0])
        self.assertFalse(p.check(ram, [], ["Hai 132 GB"], [])[0])
        self.assertTrue(p.check({"kind": "no_actions"}, [], [], step("observe", 1))[0])
        self.assertFalse(p.check({"kind": "no_actions"}, [], [], step("click", 1))[0])
        journal = step("click", 1, False, "missed") + step("done", 2)
        self.assertTrue(p.check({"kind": "result", "tool": "click", "regex": "MISSED"}, [], [], journal)[0])
        self.assertFalse(p.check({"kind": "result", "tool": "done", "regex": "missed"}, [], [], journal)[0])
        self.assertTrue(p.check({"kind": "steps", "ok": [False, True]}, [], [], journal)[0])
        self.assertFalse(p.check({"kind": "steps", "ok": [True, True]}, [], [], journal)[0])

    def test_the_replays_are_valid(self):
        tasks = p.load_tasks(p.HERE / "repliche.json", "")
        self.assertEqual(len({t["prompt"] for t in tasks}), len(tasks))
        for t in tasks:
            calls = [c["name"] for s in t["steps"] for c in s["calls"]]
            self.assertEqual(calls[-1], "done", t["id"])
            self.assertTrue(all(len(c["ok"]) == len(calls) for c in t["checks"] if c["kind"] == "steps"), t["id"])

    def test_the_drawings_are_valid(self):
        for t in p.load_tasks(p.HERE / "disegno.json", ""):
            calls = [c["name"] for s in t["steps"] for c in s["calls"]]
            scripted, free = p.checks_for(t, True), p.checks_for(t, False)
            self.assertEqual([c["kind"] for c in scripted], ["steps", "drawing"], t["id"])
            self.assertEqual(len(scripted[0]["ok"]), len(calls), t["id"])
            self.assertEqual([c["kind"] for c in free], ["drawing"], t["id"])
            self.assertTrue(free[0]["strokes"] and free[0]["ratio"] and free[0]["center"], t["id"])
            self.assertEqual("center" in scripted[1], "draw" in calls, t["id"])

    def test_compares_a_drawing_with_the_one_wanted(self):
        def sheet(path, lines, width=600, height=400):
            rows = [bytearray(b"\0" + b"\xff" * (width * 3)) for _ in range(height)]
            for line in lines:
                for (x0, y0), (x1, y1) in zip(line, line[1:]):
                    for i in range(601):
                        x, y = round(x0 + (x1 - x0) * i / 600), round(y0 + (y1 - y0) * i / 600)
                        for d in range(3):
                            rows[y + d][1 + x * 3:10 + x * 3] = bytes(9)
            path.write_bytes(p.png(width, height, b"".join(rows)))

        def scaled(lines, sx, sy):
            return [[(x * sx, y * sy) for x, y in line] for line in lines]

        tasks = {t["id"]: t for t in p.load_tasks(p.HERE / "disegno.json", "")}
        house, star = (p.strokes(tasks[i]["steps"]) for i in ("casa", "stella"))
        self.assertEqual(len(house), 3)
        with tempfile.TemporaryDirectory() as d:
            f = pathlib.Path(d, "a.png")
            for name, lines, ratio, want in (("same", scaled(house, .6, .5), (0, 9), True), ("other place and size", scaled(house, .3, .2), (0, 9), True),
                                             ("too wide", scaled(house, .9, .2), (0.4, 1.3), False), ("no roof", scaled(house[:1] + house[2:], .6, .5), (0, 9), False),
                                             ("another figure", scaled(star, .6, .5), (0, 9), False), ("blank", [], (0, 9), False)):
                sheet(f, lines)
                spec = {"kind": "drawing", "path": str(f), "strokes": house, "tolerance": 0.04, "ratio": ratio}
                self.assertEqual(p.check(spec, [], [], [])[0], want, name)
            for shift, want in ((0, True), (120, False)):
                sheet(f, [[(x * .6 + shift, y * .5 - 85) for x, y in line] for line in house])
                self.assertEqual(p.check({**spec, "ratio": (0, 9), "center": 0.05}, [], [], [])[0], want, shift)
            f.write_bytes(f.read_bytes()[:60])
            self.assertRaises(OSError, p.ink, f)

    @unittest.skipUnless(Image, "Pillow")
    def test_reads_every_kind_of_png(self):
        picture = Image.new("RGB", (40, 30), "white")
        for i in range(25):
            picture.putpixel((i, i), (i * 5, 0, 90))
        with tempfile.TemporaryDirectory() as d:
            for mode in ("RGB", "RGBA", "L", "P"):
                f = pathlib.Path(d, mode + ".png")
                picture.convert(mode).save(f)
                self.assertEqual(p.ink(f), ([(i, i) for i in range(25)], (40, 30)), mode)

    def test_the_suite_is_valid(self):
        import re
        tasks = p.load_tasks(p.HERE / "prove.json", "")
        seen = set()
        for t in tasks:
            self.assertLessEqual(set(t.get("needs", [])), seen, t["id"])
            seen.add(t["id"])
            for c in p.fill(t["checks"], {"ram_gb": "32"}):
                self.assertIn(c["kind"], ("window", "same_window_count", "ui_text", "file", "folder", "reply", "no_actions"))
                re.compile(c.get("regex", ""))
                re.compile(c.get("title", ""))
        self.assertEqual([t["id"] for t in p.load_tasks(p.HERE / "prove.json", "salva-file")], ["apri-blocco-note", "scrivi-testo", "salva-file"])


@unittest.skipUnless(sys.platform == "win32", "Windows")
class Secrets(unittest.TestCase):
    def test_reads_a_key_the_app_protected(self):
        class Blob(ctypes.Structure):
            _fields_ = [("size", ctypes.c_uint32), ("data", ctypes.c_char_p)]
        out = (ctypes.c_uint64 * 2)()
        entropy = b"iCodeDive.providerApiKey.v1"
        crypt = ctypes.WinDLL("crypt32")
        self.assertTrue(crypt.CryptProtectData(ctypes.byref(Blob(6, b"chiave")), None, ctypes.byref(Blob(len(entropy), entropy)),
                                               None, None, 1, ctypes.byref(out)))
        sealed = ctypes.string_at(out[1], out[0] & 0xFFFFFFFF)
        with tempfile.TemporaryDirectory() as d, mock.patch.object(p, "APP_DATA", pathlib.Path(d)):
            self.assertEqual(p.app_api_key(), "")
            pathlib.Path(d, "secrets.json").write_text(json.dumps({"liveApiKey": {"encrypted": base64.b64encode(sealed).decode()}}))
            self.assertEqual(p.app_api_key(), "chiave")


if __name__ == "__main__":
    unittest.main()
