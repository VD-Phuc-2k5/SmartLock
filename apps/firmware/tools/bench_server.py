"""Bench stand-in for serial-mqtt-gateway.py + server, with a camera preview page.

Answers the lock over USB serial: every card is 'valid', enrollment answers 'ok' and every
OTP is 123456. Frames the firmware streams after key B (@CAM) are shown on
http://127.0.0.1:8093 together with the latest [FACE]/[RFID]/[OTP] log lines.
For trying the firmware flow on the bench only; the real server is not involved.

Usage (close Serial Monitor first):
    python tools/bench_server.py --port COM5 --log bench.log
"""

import argparse
import json
import threading
import time
from collections import deque
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import serial

BASE = "smartlock/device/esp32-01/"
OTP = "123456"
SHOWN = (
    "<<<",
    "[FACE]",
    "[RFID]",
    "[OTP]",
    "[DOOR]",
    "[IDLE]",
    "[KEYPAD]",
    "[CAMERA]",
    "@PUB",
    "@CAMSTATE",
)

PAGE = """<!doctype html>
<html lang="vi"><head><meta charset="utf-8"><title>SmartLock bench</title>
<style>
 body{font-family:system-ui,sans-serif;margin:24px;background:#111;color:#eee}
 .wrap{display:flex;gap:24px;flex-wrap:wrap}
 img{width:640px;height:480px;object-fit:contain;background:#222;border-radius:8px}
 pre{width:560px;height:480px;overflow:auto;background:#1b1b1b;padding:12px;border-radius:8px;margin:0;font-size:13px}
 .hint{color:#aaa;max-width:1240px}
 .face{color:#7fd17f}.deny{color:#f08080}
 .final{outline:4px solid #e0b040}
 #hint{font-size:34px;font-weight:600;margin:8px 0;min-height:44px}
 .ok{color:#7fd17f}.warn{color:#f0c060}
</style></head><body>
<h2>SmartLock - camera preview &amp; bench log</h2>
<p class="hint">Sau khi quẹt thẻ (mở khóa hoặc đăng ký) camera tự stream. Mạch tự chụp khi khung hình đạt chuẩn (xem gợi ý bên dưới);
<b>#</b> trên keypad hoặc nút <b>Chụp</b> bên dưới; <b>*</b> để hủy. Ngoài bước khuôn mặt: <b>B</b> stream, <b>C</b> dừng. OTP giả lập: <b>123456</b>.</p>
<div id="hint"></div>
<p><button id="cap" style="font-size:18px;padding:8px 24px">Chụp</button> <span id="capmsg" class="hint"></span></p>
<div class="wrap"><img id="cam" alt="Chưa có ảnh - bấm B trên keypad"><pre id="log"></pre></div>
<p class="hint" id="meta"></p>
<script>
let seq = -1;
async function tick(){
  try{
    const r = await fetch('/state.json', {cache:'no-store'});
    const s = await r.json();
    if (s.seq !== seq && s.seq > 0){ seq = s.seq; const im = document.getElementById('cam'); im.src = '/frame.jpg?' + seq; im.className = s.final ? 'final' : ''; }
    document.getElementById('meta').textContent =
      s.seq ? `${s.final ? 'ẢNH ĐÃ PHÂN TÍCH' : 'Xem trước'} - khung #${s.seq} (${s.size} byte, ${s.age}s trước) - trạng thái camera: ${s.camstate}`
            : `Chưa có ảnh - bấm B trên keypad. Trạng thái camera: ${s.camstate}`;
    const VI = {"Hold still": "Giữ yên...", "Look here": "Nhìn vào camera", "Only 1 face": "Chỉ 1 người trong khung", "Move closer": "Lại gần hơn", "Move back": "Lùi ra xa", "Center face": "Đưa mặt vào giữa khung", "More light": "Thiếu sáng", "Too bright": "Quá sáng", "Cam error": "Lỗi camera"};
    const h = document.getElementById('hint');
    if (s.hint && s.camstate !== 'STOPPED' && s.camstate !== 'IDLE') {
      h.textContent = VI[s.hint] || s.hint; h.className = s.hint === 'Hold still' ? 'ok' : 'warn';
    } else { h.textContent = ''; }
    const log = document.getElementById('log');
    log.innerHTML = s.lines.map(l => {
      const e = l.replace(/&/g,'&amp;').replace(/</g,'&lt;');
      return /denied|timeout|mismatch|NO_FACE|MULTIPLE/i.test(l) ? `<span class="deny">${e}</span>`
           : /\\[FACE\\]/.test(l) ? `<span class="face">${e}</span>` : e;
    }).join('\\n');
    log.scrollTop = log.scrollHeight;
  }catch(e){}
  setTimeout(tick, 250);
}
tick();
document.getElementById('cap').onclick = async () => {
  const r = await fetch('/capture', {method:'POST'});
  document.getElementById('capmsg').textContent = r.ok ? 'Đã gửi lệnh chụp' : 'Gửi lệnh thất bại';
};
</script></body></html>"""


class Bench:
    def __init__(self, port, baud, log_path):
        self.lock = threading.Lock()
        self.jpeg = b""
        self.seq = 0
        self.frame_at = 0.0
        self.final = False
        self.hint = ""
        self.camstate = "IDLE"
        self.lines = deque(maxlen=200)
        self.log = open(log_path, "ab") if log_path else None
        self.port = serial.Serial()
        self.port.port, self.port.baudrate, self.port.timeout = port, baud, 0.2
        self.port.dtr = False
        self.port.rts = False
        self.port.open()  # no reset: the lock keeps its state

    def note(self, text):
        if self.log:
            self.log.write(text.encode(errors="replace") + b"\n")
            self.log.flush()
        if text.startswith(SHOWN) or "Guru" in text:
            print(text, flush=True)
            with self.lock:
                self.lines.append(time.strftime("%H:%M:%S ") + text)

    def send(self, topic, payload):
        self.port.write(f"@MSG\t{BASE}{topic}\t{payload}\n".encode())
        self.port.flush()
        self.note(f"<<< {topic} {payload}")

    def handle(self, text):
        if text.startswith("[FACE] hint="):
            with self.lock:
                self.hint = text[len("[FACE] hint=") :].split(" quality=")[0]
        if text.startswith("@CAMSTATE\t"):
            with self.lock:
                self.camstate = text.split("\t", 1)[1]
        if not text.startswith("@PUB\t"):
            return
        _, topic, payload = (text.split("\t") + ["", ""])[:3]
        resource = topic[len(BASE) :]
        if resource == "card/verify":
            self.send("card/verify/result", "valid")
            time.sleep(0.05)
            self.send("otp", OTP)
        elif resource == "card/enroll":
            self.send("card/enroll/result", "ok")
        elif resource == "otp/request":
            self.send("otp", OTP)

    def run(self):
        buf = b""
        while True:
            buf += self.port.read(4096)
            while b"\n" in buf:
                raw, rest = buf.split(b"\n", 1)
                line = raw.rstrip(b"\r")
                # Resync: a header may follow stray bytes (e.g. a log line that
                # landed inside the previous binary frame).
                cam = line.find(b"@CAM\t")
                if cam > 0:
                    line = line[cam:]
                if line.startswith(b"@CAM\t"):
                    fields = line.split(b"\t")
                    try:
                        size, final = int(fields[1]), b"FINAL" in fields[2:]
                    except ValueError:
                        buf = rest
                        continue
                    while len(rest) < size:
                        rest += self.port.read(size - len(rest))
                    frame, buf = rest[:size], rest[size:]
                    if frame[:2] == bytes((0xFF, 0xD8)):
                        with self.lock:
                            self.jpeg, self.seq, self.frame_at = frame, self.seq + 1, time.time()
                            self.final = final
                    continue
                buf = rest
                text = line.decode(errors="replace")
                self.note(text)
                self.handle(text)


def serve(bench, http_port):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def reply(self, status, ctype, body):
            self.send_response(status)
            self.send_header("Content-Type", ctype)
            self.send_header("Cache-Control", "no-store")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            # Only the page served here may trigger a capture.
            if self.path != "/capture" or self.headers.get("Origin") not in (
                None,
                f"http://127.0.0.1:{http_port}",
            ):
                self.reply(403, "text/plain", b"forbidden")
                return
            bench.send("face/capture", "1")
            self.reply(200, "text/plain", b"ok")

        def do_GET(self):
            path = self.path.split("?", 1)[0]
            with bench.lock:
                jpeg, seq, at, state, lines = (
                    bench.jpeg,
                    bench.seq,
                    bench.frame_at,
                    bench.camstate,
                    list(bench.lines),
                )
                final, hint = bench.final, bench.hint
            if path == "/":
                self.reply(200, "text/html; charset=utf-8", PAGE.encode())
            elif path == "/frame.jpg" and jpeg:
                self.reply(200, "image/jpeg", jpeg)
            elif path == "/state.json":
                age = round(time.time() - at, 1) if at else None
                body = json.dumps(
                    {
                        "seq": seq,
                        "size": len(jpeg),
                        "age": age,
                        "camstate": state,
                        "final": final,
                        "hint": hint,
                        "lines": lines[-60:],
                    }
                ).encode()
                self.reply(200, "application/json", body)
            else:
                self.reply(404, "text/plain", b"not found")

    ThreadingHTTPServer(("127.0.0.1", http_port), Handler).serve_forever()


def main():
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    parser.add_argument("--port", default="COM5")
    parser.add_argument("--baud", type=int, default=2000000)
    parser.add_argument("--http-port", type=int, default=8093)
    parser.add_argument("--log", help="append every serial line to this file")
    args = parser.parse_args()
    bench = Bench(args.port, args.baud, args.log)
    threading.Thread(target=serve, args=(bench, args.http_port), daemon=True).start()
    print(f"Preview: http://127.0.0.1:{args.http_port}", flush=True)
    bench.run()


if __name__ == "__main__":
    main()
