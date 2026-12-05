import errno
import json
import os
import pty
import select
import signal
import sys
import time

spec = json.load(sys.stdin)
pid, terminal = pty.fork()
if pid == 0:
    os.chdir(spec["cwd"])
    os.execve(spec["executable"], [spec["executable"], *spec["args"]], spec["env"])

output = bytearray()
sent = False
status = None
closed = False
deadline = time.monotonic() + 15
try:
    while time.monotonic() < deadline:
        ready, _, _ = select.select([] if closed else [terminal], [], [], 0.1)
        if ready:
            try:
                chunk = os.read(terminal, 65536)
            except OSError as error:
                if error.errno != errno.EIO:
                    raise
                chunk = b""
            if not chunk:
                closed = True
            else:
                output.extend(chunk)
            if not sent and b"Select an Artifact to deploy" in output:
                os.write(terminal, b"\r" if spec["action"] == "confirm" else b"\x03")
                sent = True
        finished, candidate = os.waitpid(pid, os.WNOHANG)
        if finished:
            status = candidate
            break
    if status is None:
        raise TimeoutError("CLI did not exit within 15 seconds")
    print(json.dumps({"output": output.decode("utf-8", errors="replace"), "status": os.waitstatus_to_exitcode(status), "prompted": sent}))
except BaseException as error:
    print(json.dumps({"error": str(error), "output": output.decode("utf-8", errors="replace")}))
    sys.exit(1)
finally:
    if status is None:
        try:
            os.killpg(pid, signal.SIGKILL)
        except (ProcessLookupError, PermissionError):
            pass
        os.waitpid(pid, 0)
    os.close(terminal)
