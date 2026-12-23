"""Esegue una alla volta le prove di prove.json con iCode Dive, sul desktop vero,
poi legge i log e scrive un rapporto con uno screenshot finale per prova.

    python eval/desktop/esegui_prove.py            tutte le prove
    python eval/desktop/esegui_prove.py --list     elenco delle prove
    python eval/desktop/esegui_prove.py --only calcolatrice,apri-sito
    python eval/desktop/esegui_prove.py --report eval-results/desktop/<cartella>
    python eval/desktop/esegui_prove.py --repliche  sequenze fisse, senza modello e senza rete
    python eval/desktop/esegui_prove.py --disegno   disegni in Paint (disegno.json), anche con --repliche

Ctrl+Maiusc+F12 ferma tutto.

Ogni prova è una sessione nuova, scritta e non parlata, con il modello scelto
nelle Impostazioni dell'app. La chiave API è quella in ICODE_DIVE_LIVE_API_KEY
o, se manca, quella salvata dall'app; passa solo nell'ambiente del sidecar.

In prove.json ogni prova ha un "prompt" e i "checks" che ne verificano il
risultato senza fidarsi del modello:
  window             finestra per exe/title (regex); state: foreground, open, maximized, closed
  same_window_count  nessuna finestra in più di exe/title
  ui_text            regex nel testo dei controlli di una finestra
  file               path; exists, contains (parti del testo) o lines (righe esatte)
  folder             path di una cartella che deve esistere
  reply              regex nella risposta
  no_actions         nessuna azione sul desktop
  steps              esito atteso di ogni passo, in ordine (true riuscito, false rifiutato)
  result             regex in quello che l'app ha risposto a un'azione ("tool")
  drawing            path di un PNG: la figura disegnata è quella dei tratti (drag, draw) in "steps",
                     a meno di posizione e dimensioni; ratio [min, max] larghezza/altezza;
                     center: distanza massima dal centro del foglio, in parti del foglio
"approve" (regex sul motivo) accetta le sole conferme che la prova richiede, "files"
crea i file di partenza ([larghezza, altezza] per un'immagine bianca), "needs" elenca le prove da cui dipende, "start":
"keep" lascia davanti la finestra della prova prima, "desktop" parte dal desktop. {folder} è la cartella dei
file di prova, {ram_gb} la memoria installata.

Le repliche (repliche.json) rifanno sul desktop vero le azioni scritte in
"steps", al posto di un modello: nulla lascia il PC. Le azioni dello stesso
passo partono insieme; "@ruolo:regex" sta per il primo controllo con quel ruolo
e quel nome nell'ultimo observe. "close" chiude, dopo lo screenshot, le finestre
di quei programmi aperte dalla replica.

Le prove di disegno.json valgono in tutti e due i modi: con --repliche i tratti
sono quelli scritti, e si misura quanto il mouse li segue; senza, li sceglie il
modello, e la figura deve somigliare. "steps", "result" e "ratio" contano solo
nel modo a cui servono.
"""
import argparse
import base64
import collections
import ctypes
import ctypes.wintypes as wt
import datetime
import html
import json
import math
import os
import pathlib
import queue
import re
import shutil
import struct
import subprocess
import sys
import threading
import time
import zlib

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parent.parent
APP_DATA = pathlib.Path(os.environ.get("APPDATA", "")) / "dev.opensky" / "icode_dive_desktop"
KEY_ENV = "ICODE_DIVE_LIVE_API_KEY"
READ_ONLY = {"observe", "observe_region", "wait_for_change", "mark", "plan", "done", "fail", "ask_user",
             "ask_clarification", "find_files", "list_windows"}
PASSED, FAILED, NOT_RUN = "riuscita", "fallita", "non eseguita"


class Stop(Exception):
    """L'utente ha fermato le prove."""


# --------------------------------------------------------------------- Windows

if sys.platform == "win32":
    user32 = ctypes.WinDLL("user32", use_last_error=True)
    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    gdi32 = ctypes.WinDLL("gdi32")
    dwmapi = ctypes.WinDLL("dwmapi")
    for dll, names in ((user32, ("GetForegroundWindow", "GetDC", "MonitorFromWindow")),
                       (gdi32, ("CreateCompatibleDC", "CreateCompatibleBitmap", "SelectObject")),
                       (kernel32, ("OpenProcess",))):
        for name in names:
            getattr(dll, name).restype = ctypes.c_void_p
    try:  # coordinate reali anche con schermi a scale diverse
        user32.SetProcessDpiAwarenessContext(ctypes.c_void_p(-4))
    except (AttributeError, OSError):
        pass

Window = collections.namedtuple("Window", "hwnd title exe minimized maximized")


def _exe(hwnd):
    pid = wt.DWORD()
    user32.GetWindowThreadProcessId(ctypes.c_void_p(hwnd), ctypes.byref(pid))
    handle = kernel32.OpenProcess(0x1000, False, pid)
    if not handle:
        return ""
    buf, size = ctypes.create_unicode_buffer(1024), wt.DWORD(1024)
    kernel32.QueryFullProcessImageNameW(ctypes.c_void_p(handle), 0, buf, ctypes.byref(size))
    kernel32.CloseHandle(ctypes.c_void_p(handle))
    return buf.value.rsplit("\\", 1)[-1].lower()


def windows():
    """Le finestre principali aperte, dalla più in primo piano."""
    found = []

    @ctypes.WINFUNCTYPE(wt.BOOL, ctypes.c_void_p, ctypes.c_void_p)
    def visit(hwnd, _):
        h = ctypes.c_void_p(hwnd)
        cloaked = wt.DWORD()
        dwmapi.DwmGetWindowAttribute(h, 14, ctypes.byref(cloaked), 4)
        title, cls = ctypes.create_unicode_buffer(512), ctypes.create_unicode_buffer(256)
        user32.GetWindowTextW(h, title, 512)
        user32.GetClassNameW(h, cls, 256)
        tool = user32.GetWindowLongW(h, -20) & 0x80
        if (user32.IsWindowVisible(h) and not cloaked.value and not tool and title.value.strip()
                and cls.value not in ("Progman", "WorkerW", "Shell_TrayWnd")):
            found.append(Window(hwnd, title.value, _exe(hwnd), bool(user32.IsIconic(h)), bool(user32.IsZoomed(h))))
        return True

    user32.EnumWindows(visit, None)
    return found


def focus(hwnd):
    h = ctypes.c_void_p(hwnd)
    if user32.IsIconic(h):
        user32.ShowWindow(h, 9)
    me = kernel32.GetCurrentThreadId()
    front = user32.GetForegroundWindow()
    thread = user32.GetWindowThreadProcessId(ctypes.c_void_p(front), None) if front else 0
    attached = thread and thread != me and user32.AttachThreadInput(me, thread, True)
    user32.BringWindowToTop(h)
    user32.SetForegroundWindow(h)
    if attached:
        user32.AttachThreadInput(me, thread, False)


def stop_pressed():
    return all(user32.GetAsyncKeyState(vk) & 0x8000 for vk in (0x11, 0x10, 0x7B))


def png(width, height, rows):
    """Un PNG RGB; ogni riga di rows comincia con il byte del filtro."""
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(bytes(rows), 6)) + chunk(b"IEND", b""))


def screenshot(path):
    """Salva in PNG lo schermo su cui si trova la finestra in primo piano."""
    class MonitorInfo(ctypes.Structure):
        _fields_ = [("size", wt.DWORD), ("monitor", wt.RECT), ("work", wt.RECT), ("flags", wt.DWORD)]

    info = MonitorInfo(size=ctypes.sizeof(MonitorInfo))
    monitor = user32.MonitorFromWindow(ctypes.c_void_p(user32.GetForegroundWindow()), 1)
    if not user32.GetMonitorInfoW(ctypes.c_void_p(monitor), ctypes.byref(info)):
        raise OSError("schermo non disponibile")
    r = info.monitor
    width, height = r.right - r.left, r.bottom - r.top
    screen = ctypes.c_void_p(user32.GetDC(None))
    memory = ctypes.c_void_p(gdi32.CreateCompatibleDC(screen))
    bitmap = ctypes.c_void_p(gdi32.CreateCompatibleBitmap(screen, width, height))
    old = ctypes.c_void_p(gdi32.SelectObject(memory, bitmap))
    try:
        if not gdi32.BitBlt(memory, 0, 0, width, height, screen, r.left, r.top, 0x40CC0020):
            raise OSError("cattura dello schermo non riuscita (schermo bloccato?)")
        gdi32.SelectObject(memory, old)
        header = ctypes.create_string_buffer(struct.pack("<IiiHHIIiiII", 40, width, -height, 1, 24, 0, 0, 0, 0, 0, 0))
        stride = (width * 3 + 3) & ~3
        pixels = ctypes.create_string_buffer(stride * height)
        if gdi32.GetDIBits(memory, bitmap, 0, height, pixels, header, 0) != height:
            raise OSError("lettura dello schermo non riuscita")
    finally:
        gdi32.DeleteObject(bitmap)
        gdi32.DeleteDC(memory)
        user32.ReleaseDC(None, screen)
    rows, view = bytearray(), memoryview(pixels).cast("B")
    for y in range(height):
        row = bytearray(view[y * stride:y * stride + width * 3])
        row[0::3], row[2::3] = row[2::3], row[0::3]  # BGR -> RGB
        rows += b"\0" + row

    path.write_bytes(png(width, height, rows))


UI_TEXT = r"""
$ErrorActionPreference='SilentlyContinue'
[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$root=[Windows.Automation.AutomationElement]::FromHandle([IntPtr]HWND)
$all=$root.FindAll([Windows.Automation.TreeScope]::Subtree,[Windows.Automation.Condition]::TrueCondition)
$n=0
foreach($e in $all){ if(++$n -gt 1500){break}
  $e.Current.Name
  if($e.Current.IsPassword){continue}
  $p=$null
  if($e.TryGetCurrentPattern([Windows.Automation.TextPattern]::Pattern,[ref]$p)){$p.DocumentRange.GetText(20000)}
  elseif($e.TryGetCurrentPattern([Windows.Automation.ValuePattern]::Pattern,[ref]$p)){$p.Current.Value}
}
"""


def ui_text(hwnd):
    """Il testo dei controlli di una finestra, letto con UI Automation."""
    script = base64.b64encode(UI_TEXT.replace("HWND", str(hwnd)).encode("utf-16-le")).decode()
    try:
        out = subprocess.run(["powershell", "-NoProfile", "-NonInteractive", "-EncodedCommand", script],
                             capture_output=True, timeout=30, creationflags=0x08000000)
    except subprocess.TimeoutExpired:
        return ""
    return out.stdout.decode("utf-8", "replace")


def installed_ram_gb():
    kb = ctypes.c_ulonglong()
    kernel32.GetPhysicallyInstalledSystemMemory(ctypes.byref(kb))
    return round(kb.value / 1024 / 1024)


def app_api_key():
    """La chiave salvata dall'app, decifrata con DPAPI per questo utente Windows.

    Va solo nell'ambiente del sidecar: non viene mai scritta né mostrata."""
    try:
        stored = json.loads((APP_DATA / "secrets.json").read_text("utf-8"))["liveApiKey"]["encrypted"]
        data = base64.b64decode(stored)
    except (OSError, ValueError, KeyError, TypeError):
        return ""

    class Blob(ctypes.Structure):
        _fields_ = [("size", wt.DWORD), ("data", ctypes.c_void_p)]

    def blob(raw):
        buf = ctypes.create_string_buffer(raw, len(raw))
        return buf, Blob(len(raw), ctypes.cast(buf, ctypes.c_void_p))

    keep, source = blob(data)
    keep2, entropy = blob(b"iCodeDive.providerApiKey.v1")
    out = Blob()
    if not ctypes.WinDLL("crypt32").CryptUnprotectData(ctypes.byref(source), None, ctypes.byref(entropy), None, None,
                                                       1, ctypes.byref(out)):
        return ""
    try:
        return ctypes.string_at(out.data, out.size).decode("utf-8").strip()
    finally:
        kernel32.LocalFree(ctypes.c_void_p(out.data))


# --------------------------------------------------------------------- Sidecar

class Sidecar:
    """Il sidecar di iCode Dive, via JSON-RPC su stdin/stdout."""

    def __init__(self, binary, args, env, log):
        self.log = open(log, "wb")
        self.process = subprocess.Popen([str(binary), *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        stderr=self.log, env=env, creationflags=0x08000000)
        self.messages = queue.Queue()
        self.events = collections.deque()
        self.next_id = 0
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self):
        for line in self.process.stdout:
            try:
                self.messages.put(json.loads(line))
            except ValueError:
                pass
        self.messages.put(None)

    def _message(self, timeout):
        if stop_pressed():
            raise Stop
        try:
            message = self.messages.get(timeout=min(timeout, 0.05))
        except queue.Empty:
            return None
        if message is None:
            raise RuntimeError("il sidecar si è chiuso: vedi sidecar.log")
        return message

    def call(self, method, params=None, timeout=30):
        self.next_id += 1
        request = {"jsonrpc": "2.0", "id": self.next_id, "method": method, "params": params or {}}
        self.process.stdin.write(json.dumps(request).encode() + b"\n")
        self.process.stdin.flush()
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            message = self._message(0.05)
            if not message:
                continue
            if message.get("id") == self.next_id:
                if "error" in message:
                    raise RuntimeError(f"{method}: {message['error'].get('message')}")
                return message.get("result")
            self._keep(message)
        raise RuntimeError(f"{method}: nessuna risposta")

    def _keep(self, message):
        if message.get("method") == "live.event" and message["params"].get("type") != "output_audio":
            self.events.append(message["params"])

    def event(self):
        """Il prossimo evento, o None se non ne arriva subito uno."""
        if not self.events:
            message = self._message(0.05)
            if message:
                self._keep(message)
        elif stop_pressed():
            raise Stop
        return self.events.popleft() if self.events else None

    def close(self):
        try:
            self.process.stdin.close()
            self.process.wait(5)
        except (OSError, subprocess.TimeoutExpired):
            self.process.kill()
        self.log.close()


def converse(sidecar, start, prompt, allow, timeout, quiet, approve=""):
    """Una sessione con una sola richiesta. Restituisce come è finita."""
    outcome = {"end": "", "error": "", "said": [], "session": ""}
    session = sidecar.call("live.start", start, 45)["sessionId"]
    outcome["session"] = session
    pending, partial = set(), ""
    ready = sent = turn_over = closed = False
    began = last = time.monotonic()
    try:
        while not closed:
            now = time.monotonic()
            if not sent and (ready or now - began > 20):
                sidecar.call("live.text", {"sessionId": session, "text": prompt})
                sent, began, last = True, now, now
            if now - began > timeout:
                outcome["end"] = "tempo scaduto"
                break
            if sent and turn_over and not pending and now - last > quiet:
                outcome["end"] = "risposta conclusa"
                break
            event = sidecar.event()
            if not event or event.get("sessionId", session) != session:
                continue
            kind = event["type"]
            if kind != "usage":
                last = now
            if kind == "state":
                ready = ready or event.get("state") in ("ready", "listening")
            elif kind == "output_text":
                turn_over = False
                partial += event.get("delta") or ""
                if event.get("final"):
                    outcome["said"].append((event.get("text") or partial).strip())
                    partial = ""
            elif kind == "tool_call":
                turn_over = False
                pending.add(event.get("callId"))
            elif kind == "tool_result":
                pending.discard(event.get("callId"))
                # Il modello deve ancora commentare il risultato, ma può anche tacere.
                turn_over = turn_over or not pending
                last = now + 10
            elif kind == "tool_cancelled":
                pending.difference_update(event.get("callIds") or [])
            elif kind == "approval_request":
                expected = bool(approve and re.search(approve, event.get("reason") or "", re.I))
                sidecar.call("confirm.response", {"requestId": event["requestId"], "allow": allow or expected})
            elif kind == "turn_end":
                turn_over = True
            elif kind == "error":
                outcome["error"] = f"{event.get('code')}: {event.get('message')}"
            elif kind == "closed":
                closed = True
                outcome["end"] = {"completed": "dichiarata completata", "failed": "dichiarata non riuscita"}.get(
                    event.get("reason"), f"sessione chiusa ({event.get('reason')})")
    finally:
        if partial.strip():
            outcome["said"].append(partial.strip())
        if not closed:
            try:
                sidecar.call("live.stop", {"sessionId": session}, 10)
            except (RuntimeError, Stop, OSError):
                pass
    return outcome


# ------------------------------------------------------------------- Controlli

def read_text(path):
    data = pathlib.Path(path).read_bytes()
    if data[:2] in (b"\xff\xfe", b"\xfe\xff"):
        return data.decode("utf-16")
    try:
        return data.decode("utf-8-sig")
    except UnicodeDecodeError:
        return data.decode("cp1252", "replace")


def ink(path):
    """I punti non bianchi di un PNG a 8 bit, come li salva Paint."""
    data = pathlib.Path(path).read_bytes()
    try:
        width, height, depth, color, _, _, interlaced = struct.unpack(">IIBBBBB", data[16:29])
        size = {0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[color]
        if data[:4] != b"\x89PNG" or depth != 8 or interlaced:
            raise ValueError
        packed, palette, at = b"", b"", 8
        while at < len(data):
            length, kind = struct.unpack(">I4s", data[at:at + 8])
            packed += data[at + 8:at + 8 + length] if kind == b"IDAT" else b""
            palette = data[at + 8:at + 8 + length] if kind == b"PLTE" else palette
            at += length + 12
        raw = zlib.decompress(packed)
        stride, before, points = width * size, bytes(width * size), []
        channels = {0: 1, 2: 3, 4: 1, 6: 3}.get(color)
        for y in range(height):
            start = y * (stride + 1)
            how, row = raw[start], bytearray(raw[start + 1:start + 1 + stride])
            for i in range(stride) if how else ():
                a, b, c = (row[i - size], before[i], before[i - size]) if i >= size else (0, before[i], 0)
                if how == 4:
                    pa, pb, pc = abs(b - c), abs(a - c), abs(a + b - 2 * c)
                    guess = a if pa <= pb and pa <= pc else b if pb <= pc else c
                else:
                    guess = (0, a, b, (a + b) // 2)[how]
                row[i] = (row[i] + guess) & 255
            before = row
            if row.count(255) == stride and color != 3:
                continue
            for x in range(width):
                at = x * size
                rgb = palette[row[at] * 3:row[at] * 3 + 3] if color == 3 else row[at:at + channels]
                if min(rgb) < 160:
                    points.append((x, y))
        return points, (width, height)
    except (struct.error, zlib.error, KeyError, IndexError, ValueError):
        raise OSError("immagine non leggibile") from None


def strokes(steps):
    """I tratti (drag, draw) scritti nei passi di una replica, come liste di punti."""
    found = []
    for step in steps:
        for call in step.get("calls", []):
            given = call.get("input") or {}
            for name, drag in ([(s["tool"], s["input"]) for s in given["steps"]] if call["name"] == "act" else [(call["name"], given)]):
                if name == "drag":
                    ends = drag["from"]["point"], drag["to"]["point"]
                    found.append([(p["x"], p["y"]) for p in (ends[0], *drag.get("path", []), ends[1])])
                for stroke in drag["strokes"] if name == "draw" else ():
                    points = [(p["x"], p["y"]) for p in stroke["points"]]
                    if stroke.get("kind") == "rectangle":
                        (x0, y0), (x1, y1) = points
                        points = [(x0, y0), (x1, y0), (x1, y1), (x0, y1), (x0, y0)]
                    elif stroke.get("kind") == "ellipse":
                        (x0, y0), (x1, y1) = points
                        points = [((x0 + x1 + (x1 - x0) * math.cos(i * math.pi / 20)) / 2, (y0 + y1 + (y1 - y0) * math.sin(i * math.pi / 20)) / 2)
                                  for i in range(41)]
                    found.append(points)
    return found


def likeness(drawn, wanted, tolerance):
    """Quanta parte della figura voluta c'è e quanta parte del disegno ne fa parte,
    dopo aver portato tutte e due nello stesso riquadro."""
    line = []
    for stroke in wanted:
        for (x0, y0), (x1, y1) in zip(stroke, stroke[1:]):
            n = max(1, math.ceil(math.hypot(x1 - x0, y1 - y0) / 4))
            line += [(x0 + (x1 - x0) * i / n, y0 + (y1 - y0) * i / n) for i in range(n + 1)]

    def framed(points):
        xs, ys = [p[0] for p in points], [p[1] for p in points]
        w, h = max(xs) - min(xs) or 1, max(ys) - min(ys) or 1
        return [((x - min(xs)) / w, (y - min(ys)) / h) for x, y in points]

    def near(points, others):
        return sum(any(math.hypot(x - a, y - b) <= tolerance for a, b in others) for x, y in points) / len(points)

    drawn, line = framed(drawn), framed(line)
    drawn = drawn[::max(1, len(drawn) // 2000)]
    return near(line, drawn), near(drawn, line)


def matching(spec, among):
    return [w for w in among if (not spec.get("exe") or w.exe == spec["exe"].lower())
            and (not spec.get("title") or re.search(spec["title"], w.title, re.I))]


def check(spec, before, said, journal):
    """Verifica un risultato senza fidarsi del modello: (riuscito, spiegazione)."""
    kind = spec["kind"]
    what = spec.get("title") or spec.get("exe") or spec.get("path", "")
    if kind == "window":
        found, state = matching(spec, windows()), spec["state"]
        if state == "closed":
            return not found, f"finestra {what} chiusa" if not found else f"la finestra {found[0].title!r} è ancora aperta"
        if not found:
            return False, f"nessuna finestra {what} aperta"
        if state == "foreground":
            front = user32.GetForegroundWindow()
            shown = next((w for w in windows() if w.hwnd == front), None)
            ok = any(w.hwnd == front for w in found)
            return ok, f"in primo piano: {shown.title if shown else 'nessuna finestra'!r}"
        if state == "maximized":
            return any(w.maximized for w in found), "finestra a tutto schermo" if any(
                w.maximized for w in found) else "la finestra non è a tutto schermo"
        return True, f"aperta: {found[0].title!r}"
    if kind == "same_window_count":
        was, now = len(matching(spec, before)), len(matching(spec, windows()))
        return was == now, f"finestre {what}: {was} prima, {now} dopo"
    if kind == "ui_text":
        found = matching(spec, windows())
        if not found:
            return False, f"nessuna finestra {what} aperta"
        ok = any(re.search(spec["regex"], ui_text(w.hwnd), re.I | re.M) for w in found[:3])
        return ok, f"testo {'trovato' if ok else 'non trovato'} nella finestra: {spec['regex']}"
    if kind == "folder":
        ok = os.path.isdir(spec["path"])
        return ok, f"cartella {what} {'presente' if ok else 'assente'}"
    if kind == "file":
        exists = os.path.isfile(spec["path"])
        if not spec.get("exists", True):
            return not exists, f"file {what} {'ancora presente' if exists else 'non più presente'}"
        if not exists:
            return False, f"file {what} assente"
        text = read_text(spec["path"])
        if "lines" in spec:
            lines = [line.strip() for line in text.splitlines() if line.strip()]
            return lines == spec["lines"], f"righe del file: {lines}"
        missing = [part for part in spec.get("contains", []) if part not in text]
        return not missing, f"contenuto del file: {text[:200]!r}"
    if kind == "drawing":
        points, (width, height) = ink(spec["path"])
        if not points:
            return False, f"foglio {what} ancora bianco"
        there, right = likeness(points, spec["strokes"], spec["tolerance"])
        xs, ys = [p[0] for p in points], [p[1] for p in points]
        ratio = (max(xs) - min(xs) + 1) / (max(ys) - min(ys) + 1)
        low, high = spec.get("ratio", (0, math.inf))
        off = max(abs((max(xs) + min(xs) + 1) / 2 / width - 0.5), abs((max(ys) + min(ys) + 1) / 2 / height - 0.5))
        return (there >= 0.9 and right >= 0.9 and low <= ratio <= high and off <= spec.get("center", 1),
                f"figura presente al {there:.0%}, tratti al posto giusto {right:.0%}, larghezza/altezza {ratio:.2f}"
                + (f" (previsto {low}-{high})" if "ratio" in spec else "")
                + (f", distanza dal centro {off:.0%} (massimo {spec['center']:.0%})" if "center" in spec else ""))
    if kind == "reply":
        ok = bool(re.search(spec["regex"], " ".join(said), re.I))
        return ok, f"risposta {'corretta' if ok else 'senza il dato atteso'} ({spec['regex']})"
    if kind == "result":
        texts = [e.get("text") or e.get("error") or "" for e in journal if e["type"] == "tool_result" and e["name"] == spec["tool"]]
        ok = any(re.search(spec["regex"], t, re.I) for t in texts)
        return ok, f"il risultato di {spec['tool']} {'riporta' if ok else 'non riporta'} {spec['regex']}"
    if kind == "steps":
        got = [bool(e.get("ok")) for e in journal if e["type"] == "tool_result"]
        words = " ".join("sì" if ok else "no" for ok in got)
        if got == spec["ok"]:
            return True, f"passi come previsto: {words}"
        return False, f"passi riusciti: {words or 'nessuno'}; previsti: {' '.join('sì' if ok else 'no' for ok in spec['ok'])}"
    if kind == "no_actions":
        used = sorted({e["name"] for e in journal if e["type"] == "tool_call"} - READ_ONLY)
        return not used, "nessuna azione" if not used else "azioni non richieste: " + ", ".join(used)
    raise ValueError(f"controllo sconosciuto: {kind}")


def run_checks(task, before, said, journal, wait=5):
    """Ripete i controlli per qualche secondo: un programma può essere lento."""
    end = time.monotonic() + wait
    while True:
        results = []
        for spec in task["checks"]:
            try:
                ok, detail = check(spec, before, said, journal)
            except OSError as e:
                ok, detail = False, f"controllo non riuscito: {e}"
            results.append({"ok": bool(ok), "detail": detail})
        if all(r["ok"] for r in results) or time.monotonic() > end:
            return results
        time.sleep(0.5)


# ---------------------------------------------------------------- Analisi log

def read_journal(path):
    entries = []
    try:
        for line in path.read_text("utf-8").splitlines():
            try:
                entries.append(json.loads(line))
            except ValueError:
                pass
    except OSError:
        pass
    return entries


def spoken(journal):
    """Quello che il modello ha detto, compreso il riassunto finale."""
    said = []
    for e in journal:
        text = e.get("text") if e["type"] == "assistant_text" else ""
        if e["type"] == "tool_call" and e.get("name") in ("done", "fail"):
            given = e.get("input") or {}
            text = given.get("summary") or given.get("reason")
        if text:
            said.append(text)
    return said


CAUSES = [  # vale la prima: i rifiuti ripetono la causa dell'azione prima
    ("not done:", "\"fatto\" respinto dopo un'azione fallita"),
    ("you sent just before did not succeed", "azione scartata perché quella prima era fallita"),
    ("stale_element", "elemento non più nell'elenco"),
    ("user took over", "input dell'utente durante la prova"),
    ("approval denied", "conferma negata dallo script"),
    ("typed text check", "testo scritto male"),
    ("stale", "schermo cambiato rispetto a quanto visto dal modello"),
    ("target_not_found", "elemento da cliccare non trovato"),
    ("target_low_confidence", "elemento da cliccare ambiguo"),
    ("clarification", "richiesta di chiarimento"),
    ("loop", "azione ripetuta troppe volte"),
]


def cause(error):
    low = (error or "").lower()
    return next((name for key, name in CAUSES if key in low), "altro errore")


def analyze(journal):
    """Che cosa è andato bene e che cosa no, dal diario di una sessione."""
    calls = {e.get("toolCallId"): e for e in journal if e["type"] == "tool_call"}
    steps, failures, useless = [], collections.Counter(), 0
    for e in journal:
        if e["type"] != "tool_result":
            continue
        verdict = e.get("verdict") or {}
        no_effect = bool(e.get("ok")) and verdict.get("kind") == "contradicted"
        useless += no_effect
        if not e.get("ok"):
            failures[cause(e.get("error"))] += 1
        steps.append({"name": e.get("name", ""), "input": calls.get(e.get("toolCallId"), {}).get("input"),
                      "ok": bool(e.get("ok")), "no_effect": no_effect, "ms": e.get("elapsedMs", 0),
                      "result": e.get("error") if not e.get("ok") else e.get("text", "")})
    repeated = collections.Counter(json.dumps([c["name"], c.get("input")], sort_keys=True)
                                   for c in calls.values() if c["name"] not in READ_ONLY)
    return {
        "steps": steps, "failures": dict(failures), "no_effect": useless,
        "repeated": sum(n - 1 for n in repeated.values() if n > 1),
        "claimed_done": any(s["name"] == "done" and s["ok"] for s in steps),
        "claimed_failed": any(s["name"] == "fail" and s["ok"] for s in steps),
        "asked": any(s["name"] == "ask_clarification" for s in steps),
        "denied": sum(1 for e in journal if e["type"] == "approval_resolved" and not e.get("allowed")),
    }


def judge(result):
    """Esito della prova e osservazioni."""
    a, notes = result["analysis"], []
    checks = result["checks"]
    if not checks:
        result["outcome"], result["notes"] = NOT_RUN, [result["error"] or "prova non conclusa"]
        return
    passed = all(c["ok"] for c in checks)
    if not passed:
        if a["claimed_done"]:
            notes.append("Ha dichiarato di aver finito, ma il risultato non c'è.")
        elif a["claimed_failed"]:
            notes.append("Ha ammesso di non esserci riuscito.")
        if a["asked"]:
            notes.append("Ha chiesto un chiarimento invece di agire.")
        if result["end"] == "tempo scaduto":
            notes.append("Non ha finito nel tempo massimo.")
        if not a["steps"] and not any(c["ok"] for c in checks):
            notes.append("Non ha usato nessuno strumento.")
        if a["denied"]:
            notes.append("Si è fermato su un'azione che chiede conferma (vedi --approvals).")
        if result.get("needs_failed"):
            notes.append("Dipende da una prova non riuscita: " + ", ".join(result["needs_failed"]) + ".")
    elif a["claimed_failed"]:
        notes.append("Il risultato c'è, ma ha dichiarato di non esserci riuscito.")
    notes += [f"{n} × {name}" for name, n in sorted(a["failures"].items(), key=lambda x: -x[1])]
    if a["no_effect"]:
        notes.append(f"{a['no_effect']} azioni senza effetto visibile")
    if a["repeated"]:
        notes.append(f"{a['repeated']} azioni ripetute uguali")
    if result["error"]:
        notes.append("Errore della sessione: " + result["error"])
    result["outcome"], result["notes"] = PASSED if passed else FAILED, notes


# ------------------------------------------------------------------- Rapporto

STYLE = """body{font:15px/1.5 'Segoe UI',sans-serif;max-width:1080px;margin:2em auto;padding:0 1em;color:#1d2330;background:#fff}
table{border-collapse:collapse;width:100%;margin:1em 0}td,th{border-bottom:1px solid #d9dde5;padding:.45em .6em;text-align:left;vertical-align:top}
.riuscita{color:#0b6b3a}.fallita{color:#b3261e}.non{color:#7a5a00}section{border-top:2px solid #d9dde5;margin-top:2.5em}
img{max-width:100%;border:1px solid #d9dde5}code{overflow-wrap:anywhere;font-size:13px}summary{cursor:pointer}
.no td{background:#fdf0ef}.nullo td{background:#fff8e5}"""


def write_report(out, results, meta):
    for r in results:
        r["analysis"] = analyze(read_journal(out / r["folder"] / "journal.jsonl"))
        judge(r)
    (out / "risultati.json").write_text(json.dumps({"meta": meta, "results": results}, ensure_ascii=False, indent=2), "utf-8")
    e = html.escape
    count = collections.Counter(r["outcome"] for r in results)
    causes = collections.Counter()
    for r in results:
        causes.update(r["analysis"]["failures"])
    false_done = [r["id"] for r in results if r["outcome"] == FAILED and r["analysis"]["claimed_done"]]
    page = [f"<!doctype html><html lang=it><meta charset=utf-8><title>Prove iCode Dive</title><style>{STYLE}</style>",
            f"<h1>Prove iCode Dive: {count[PASSED]} riuscite su {len(results)}</h1>",
            f"<p>{e(meta['started'])} · {e(meta['provider'])} {e(meta['model'])} · policy {e(meta['policy'])} · "
            f"conferme: {e(meta['approvals'])} · fallite {count[FAILED]}, non eseguite {count[NOT_RUN]}</p>"]
    if meta.get("stopped"):
        page.append(f"<p class=fallita>Prove interrotte: {e(meta['stopped'])}</p>")
    if false_done:
        page.append(f"<p><b>Dichiarate finite ma non riuscite:</b> {e(', '.join(false_done))}</p>")
    if causes:
        page.append("<p><b>Passi falliti, per causa:</b> " + e("; ".join(f"{k} ({n})" for k, n in causes.most_common())) + "</p>")
    page.append("<table><tr><th>#<th>Prova<th>Esito<th>Passi<th>Durata<th>Osservazioni</tr>")
    for i, r in enumerate(results, 1):
        bad = sum(not s["ok"] for s in r["analysis"]["steps"])
        page.append(f"<tr><td>{i}<td><a href='#{e(r['id'])}'>{e(r['id'])}</a><td class='{r['outcome']}'>{r['outcome']}"
                    f"<td>{len(r['analysis']['steps'])}{f' ({bad} falliti)' if bad else ''}<td>{r['seconds']:.0f} s"
                    f"<td>{'<br>'.join(e(n) for n in r['notes'])}</tr>")
    page.append("</table>")
    for r in results:
        page.append(f"<section id='{e(r['id'])}'><h2>{e(r['id'])}: <span class='{r['outcome']}'>{r['outcome']}</span></h2>"
                    f"<p><b>Richiesta:</b> {e(r['prompt'])}</p><p><b>Risposta:</b> {e(' '.join(r['said']) or '(nessuna)')}<br>"
                    f"<b>Fine:</b> {e(r['end'] or '-')}</p><ul>")
        page += [f"<li class='{PASSED if c['ok'] else FAILED}'>{'✓' if c['ok'] else '✗'} {e(c['detail'])}" for c in r["checks"]]
        page.append("</ul>")
        if r["screenshot"]:
            shot = f"{r['folder']}/{r['screenshot']}"
            page.append(f"<a href='{e(shot)}'><img loading=lazy src='{e(shot)}' alt='Schermo alla fine della prova {e(r['id'])}'></a>")
        page.append(f"<details><summary>Passi ({len(r['analysis']['steps'])})</summary><table>")
        for s in r["analysis"]["steps"]:
            row = "no" if not s["ok"] else "nullo" if s["no_effect"] else ""
            page.append(f"<tr class='{row}'><td>{e(s['name'])}<td><code>{e(json.dumps(s['input'], ensure_ascii=False))}</code>"
                        f"<td>{e(s['result'] or '')}<td>{s['ms']} ms</tr>")
        page.append(f"</table><a href='{e(r['folder'])}/journal.jsonl'>journal.jsonl</a></details></section>")
    (out / "rapporto.html").write_text("\n".join(page), "utf-8")


# ----------------------------------------------------------------- Esecuzione

def load_tasks(path, only):
    tasks = json.loads(path.read_text("utf-8"))["tasks"]
    ids = [t["id"] for t in tasks]
    if len(set(ids)) != len(ids) or any(not re.fullmatch(r"[a-z0-9-]+", i) for i in ids):
        sys.exit("Gli id delle prove devono essere unici, con sole lettere minuscole, cifre e trattini.")
    if not only:
        return tasks
    wanted = [i.strip() for i in only.split(",") if i.strip()]
    if unknown := set(wanted) - set(ids):
        sys.exit("Prove sconosciute: " + ", ".join(sorted(unknown)))
    by_id = {t["id"]: t for t in tasks}
    for i in wanted:  # cresce mentre la si scorre: anche le prove da cui dipendono
        wanted += [n for n in by_id[i].get("needs", []) if n not in wanted]
    return [t for t in tasks if t["id"] in wanted]


def checks_for(task, scripted):
    """I controlli adatti a tratti scritti (precisione del mouse) o scelti dal modello (somiglianza)."""
    if "steps" not in task:
        return task["checks"]
    checks = [dict(c) for c in task["checks"] if scripted or c["kind"] not in ("steps", "result")]
    for c in checks:
        if c["kind"] == "drawing":
            c["strokes"], c["tolerance"] = strokes(task["steps"]), 0.04 if scripted else 0.12
            drawn_by_app = any(call["name"] == "draw" for step in task["steps"] for call in step["calls"])
            if not scripted or drawn_by_app:  # con i drag scritti dipendono dalla finestra
                c["center"] = 0.03 if scripted else 0.08
            else:
                c.pop("ratio", None)
    return checks


def fill(value, names):
    if isinstance(value, str):
        for name, text in names.items():
            value = value.replace("{" + name + "}", text)
        return value
    if isinstance(value, list):
        return [fill(v, names) for v in value]
    if isinstance(value, dict):
        return {k: fill(v, names) for k, v in value.items()}
    return value


def neutral_window(folder):
    """Porta davanti Esplora file sulla cartella delle prove: un inizio uguale per
    tutte, senza finestre dell'utente in vista."""
    def ours():
        return next((w for w in windows() if w.exe == "explorer.exe" and folder.name in w.title), None)

    window = ours()
    if not window:
        subprocess.Popen(["explorer.exe", str(folder)])
        end = time.monotonic() + 10
        while not window and time.monotonic() < end:
            time.sleep(0.2)
            window = ours()
        time.sleep(1.5)  # la cartella appena aperta si sta ancora disegnando
    if window:
        focus(window.hwnd)
        time.sleep(0.8)


def show_desktop():
    """Mette davanti il desktop, senza nessuna finestra."""
    user32.FindWindowW.restype = ctypes.c_void_p
    for w in windows():
        if not w.minimized:
            user32.ShowWindowAsync(ctypes.c_void_p(w.hwnd), 6)
    time.sleep(0.8)
    focus(user32.FindWindowW("Progman", None))
    time.sleep(0.5)


def close_new_windows(exes, before):
    """Chiude le finestre di questi programmi che prima non c'erano."""
    known = {w.hwnd for w in before}
    for _ in range(3):  # prima una finestra di dialogo, poi quella a cui appartiene
        opened = [w for w in windows() if w.exe in exes and w.hwnd not in known]
        if not opened:
            return
        user32.PostMessageW(ctypes.c_void_p(opened[0].hwnd), 0x0010, None, None)
        time.sleep(0.7)


def check_binary(binary):
    if not binary.is_file():
        sys.exit(f"Manca il sidecar: {binary}\nCompilalo: cd sidecar; go build -o bin/icode-dive-sidecar.exe ./cmd/sidecar")
    built = binary.stat().st_mtime
    if any(f.stat().st_mtime > built for f in (REPO / "sidecar").rglob("*.go") if not f.name.endswith("_test.go")):
        print("ATTENZIONE: il codice è più recente del sidecar compilato. Ricompila, o proverai la versione vecchia.")


def running(names):
    out = subprocess.run(["tasklist", "/fo", "csv", "/nh"], capture_output=True, creationflags=0x08000000).stdout
    return [n for n in names if n.encode() in out.lower()]


def main():
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    parser = argparse.ArgumentParser(description="Prove di iCode Dive sul desktop vero, con rapporto finale.")
    parser.add_argument("--tasks", type=pathlib.Path, help="file delle prove (predefinito: prove.json, o repliche.json con --repliche)")
    parser.add_argument("--only", help="id delle prove da eseguire, separati da virgola")
    parser.add_argument("--list", action="store_true", help="elenca le prove ed esce")
    parser.add_argument("--report", type=pathlib.Path, help="riscrive il rapporto di una cartella già eseguita")
    parser.add_argument("--approvals", choices=["deny", "allow"], default="deny",
                        help="risposta alle richieste di conferma (cancellazioni, invii, ...); predefinita: deny")
    parser.add_argument("--timeout", type=float, default=150, help="secondi al massimo per prova")
    parser.add_argument("--quiet", type=float, help="secondi di silenzio dopo cui la risposta è conclusa")
    parser.add_argument("--sidecar", type=pathlib.Path, default=REPO / "sidecar" / "bin" / "icode-dive-sidecar.exe")
    parser.add_argument("--out", type=pathlib.Path, help="cartella dei risultati (predefinita: eval-results/desktop/<ora>)")
    parser.add_argument("--keep-windows", action="store_true", help="non riduce a icona le finestre aperte")
    parser.add_argument("--yes", action="store_true", help="parte senza chiedere")
    parser.add_argument("--repliche", action="store_true", help="rifà sequenze fisse sul desktop vero, senza modello e senza rete")
    parser.add_argument("--disegno", action="store_true", help="prove di disegno in Paint (disegno.json), con il modello o con --repliche")
    parser.add_argument("--mock", action="store_true", help="collaudo dello script: modello e desktop finti")
    args = parser.parse_args()

    if args.report:
        saved = json.loads((args.report / "risultati.json").read_text("utf-8"))
        write_report(args.report, saved["results"], saved["meta"])
        print(args.report / "rapporto.html")
        return 0
    if args.mock and args.repliche:
        sys.exit("--mock e --repliche non vanno insieme.")
    offline = args.mock or args.repliche
    tasks = load_tasks(args.tasks or HERE / ("disegno.json" if args.disegno else "repliche.json" if args.repliche else "prove.json"), args.only)
    if args.repliche and any("steps" not in t for t in tasks):
        sys.exit("Con --repliche ogni prova deve avere i suoi \"steps\".")
    # Una replica tace anche mentre aspetta il passo dopo ("wait_ms").
    pause = max((step.get("wait_ms", 0) for t in tasks for step in t.get("steps", [])), default=0) / 1000
    quiet = args.quiet or (2 + pause if args.repliche else 8)
    if args.list:
        for t in tasks:
            print(f"{t['id']:24} {t['prompt']}")
        return 0
    if sys.platform != "win32":
        sys.exit("Le prove sul desktop funzionano solo su Windows.")
    check_binary(args.sidecar)
    if not args.mock and (busy := running(["icode_dive_desktop.exe", "icode-dive-sidecar.exe"])):
        sys.exit("Chiudi prima iCode Dive (in esecuzione: " + ", ".join(busy) + ").")

    try:
        settings = json.loads((APP_DATA / "settings.json").read_text("utf-8"))
    except (OSError, ValueError):
        settings = {}
    provider = "mock" if offline else settings.get("liveProvider", "")
    env = dict(os.environ)
    if offline:  # nessuna chiave e nessun servizio esterno
        env = {k: v for k, v in env.items() if not k.startswith("ICODE_DIVE_")}
    elif not provider:
        sys.exit("Scegli prima il modello nelle Impostazioni di iCode Dive.")
    elif not env.get(KEY_ENV):
        env[KEY_ENV] = app_api_key()
        if not env[KEY_ENV]:
            sys.exit("Nessuna chiave API: salvala nelle Impostazioni di iCode Dive.")

    now = datetime.datetime.now()
    out = (args.out or REPO / "eval-results" / "desktop" / now.strftime("%Y%m%d-%H%M%S")).resolve()
    folder = out / "OpenSkyTest" if args.mock else pathlib.Path.home() / "OpenSkyTest" / now.strftime("prove-%d%m-%H%M%S")
    policy = settings.get("policy") if settings.get("policy") in ("review", "auto") else "auto"
    if policy == "review" and args.approvals == "deny":
        policy = "auto"  # altrimenti ogni azione verrebbe negata
    meta = {"started": now.strftime("%d/%m/%Y %H:%M"), "provider": provider,
            "model": "(azioni scritte)" if args.repliche else "" if args.mock else settings.get("liveModel", ""), "policy": policy,
            "approvals": "consentite" if args.approvals == "allow" else "negate", "folder": str(folder)}

    if not args.yes and not args.mock:
        sent = ("- Nessun modello: niente lascia questo PC.\n" if args.repliche else
                f"- Le schermate delle finestre usate vanno a {provider}; il rapporto resta su questo PC.\n")
        print(f"{len(tasks)} prove, circa {max(1, len(tasks) * (15 if args.repliche else 45) // 60)} minuti. Mouse e tastiera saranno usati da iCode Dive: non toccarli.\n"
              "- Salva e chiudi i tuoi documenti, soprattutto quelli nel Blocco note.\n"
              "- Le finestre aperte vengono ridotte a icona e ripristinate alla fine.\n"
              f"{sent}"
              f"- I file di prova vanno in {folder}\n"
              "- Per fermare tutto: Ctrl+Maiusc+F12.")
        if input("Parto? [s/N] ").strip().lower() not in ("s", "si", "sì"):
            return 1

    out.mkdir(parents=True, exist_ok=True)
    folder.mkdir(parents=True, exist_ok=True)
    names = {"folder": str(folder), "ram_gb": str(installed_ram_gb())}
    extra = ["--enable-mock-provider"] if offline else []
    if args.repliche:
        script = out / "copione.json"
        script.write_text(json.dumps({t["prompt"]: t["steps"] for t in fill(tasks, names)}, ensure_ascii=False, indent=2), "utf-8")
        extra += ["--mock-script", str(script)]
    data = out / "data"
    sidecar = Sidecar(args.sidecar, ["--policy", policy, "--data-dir", str(data), "--bridge",
                                     "mock" if args.mock else "auto", *extra], env, out / "sidecar.log")
    env.pop(KEY_ENV, None)
    start = {"provider": provider, "model": meta["model"], "region": settings.get("liveRegion", ""),
             "workspaceId": settings.get("liveWorkspaceId", ""), "vadMode": "manual", "saveTranscript": True,
             "outputAudio": settings.get("liveSpeakReplies", True), "fileSearch": settings.get("fileSearch", False),
             "video": {"enabled": True, "fps": settings.get("liveFps", 1)}}
    if args.mock:
        start = {"provider": "mock", "saveTranscript": True}
    elif args.repliche:
        start = {"provider": "mock", "saveTranscript": True, "video": {"enabled": True, "fps": 1}}

    front = user32.GetForegroundWindow()
    hidden, results, broken = [], [], 0
    try:
        sidecar.call("ping")
        if not args.mock and not args.keep_windows:
            hidden = [w.hwnd for w in windows() if not w.minimized]
            for hwnd in hidden:
                user32.ShowWindowAsync(ctypes.c_void_p(hwnd), 6)
            time.sleep(1)
        for i, raw in enumerate(tasks, 1):
            task = fill(raw, names)
            task["checks"] = checks_for(task, args.repliche)
            print(f"[{i}/{len(tasks)}] {task['id']} ... ", end="", flush=True)
            for name, content in task.get("files", {}).items():
                target = folder / name
                if name.endswith("\\"):
                    target.mkdir(parents=True, exist_ok=True)
                elif isinstance(content, list):
                    target.write_bytes(png(*content, (b"\0" + b"\xff" * (content[0] * 3)) * content[1]))
                else:
                    target.write_bytes(content.encode("utf-8"))
            if not args.mock and task.get("start") == "desktop":
                show_desktop()
            elif not args.mock and task.get("start") != "keep":
                neutral_window(folder)
            result = {"id": task["id"], "prompt": task["prompt"], "folder": f"{i:02}-{task['id']}", "end": "", "error": "",
                      "said": [], "checks": [], "screenshot": "", "seconds": 0.0,
                      "needs_failed": [r["id"] for r in results if r["id"] in task.get("needs", []) and r["outcome"] != PASSED]}
            place = out / result["folder"]
            place.mkdir(exist_ok=True)
            before, began = windows(), time.monotonic()
            known = set((data / "runs").glob("*"))
            stopped = None
            try:
                result.update(converse(sidecar, start, task["prompt"], args.approvals == "allow", task.get("timeout", args.timeout), quiet, task.get("approve", "")))
            except Stop as e:
                stopped, result["error"] = e, "fermata con Ctrl+Maiusc+F12"
            except RuntimeError as e:
                result["error"] = str(e)
            result["seconds"] = time.monotonic() - began
            time.sleep(0.5)  # il sidecar chiude i suoi file
            for run in set((data / "runs").glob("*")) - known:
                for log in ("journal.jsonl", "run.json"):
                    if (run / log).is_file():
                        shutil.copy2(run / log, place / log)
            journal = read_journal(place / "journal.jsonl")
            result["said"] = spoken(journal) or result["said"]
            acted = any(e["type"] == "tool_call" for e in journal)
            if not stopped and (acted or result["said"]):
                result["checks"] = run_checks(task, before, result["said"], journal, 0 if args.mock else 5)
            if not args.mock:
                try:
                    screenshot(place / "schermo.png")
                    result["screenshot"] = "schermo.png"
                except OSError as e:
                    result["error"] = (result["error"] + "; " if result["error"] else "") + f"screenshot: {e}"
                if task.get("close"):
                    close_new_windows(task["close"], before)
            result["analysis"] = analyze(journal)
            judge(result)
            results.append(result)
            write_report(out, results, meta)
            print(f"{result['outcome']} ({result['seconds']:.0f} s)")
            if stopped:
                raise stopped
            broken = broken + 1 if result["outcome"] == NOT_RUN else 0
            if broken == 3:
                meta["stopped"] = "tre prove di fila non eseguite. " + result["error"]
                break
    except (Stop, KeyboardInterrupt):
        meta["stopped"] = "dall'utente"
        print("\nFermato.")
    except RuntimeError as e:
        meta["stopped"] = str(e)
        print("\nErrore:", e)
    finally:
        sidecar.close()
        for hwnd in reversed(hidden):
            if user32.IsIconic(ctypes.c_void_p(hwnd)):
                user32.ShowWindowAsync(ctypes.c_void_p(hwnd), 9)
        if hidden and front:
            time.sleep(0.5)
            focus(front)
    write_report(out, results, meta)
    passed = sum(r["outcome"] == PASSED for r in results)
    print(f"\n{passed} riuscite su {len(results)} eseguite ({len(tasks)} previste).\nRapporto: {out / 'rapporto.html'}")
    if not args.mock:
        os.startfile(out / "rapporto.html")
    return 0 if passed == len(tasks) else 1


if __name__ == "__main__":
    sys.exit(main())
