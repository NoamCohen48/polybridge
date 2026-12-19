"""serve() exits when the shim goes away: its stdin pipe closes."""

import contextlib
import os
import signal
import subprocess
import sys
import textwrap
import threading
import time

import grpc

from polybridge.v1 import provider_pb2 as pb
from polybridge.v1 import provider_pb2_grpc as rpc

PROVIDER = textwrap.dedent(
    """
    import time
    from polybridge import Provider, Resource

    app = Provider("slow", version="1.0.0")

    @app.resource("thing")
    class Thing(Resource):
        id: str

        def read(self, ctx):
            time.sleep(60)  # a handler stuck in a slow call
            return self

    app.serve()
    """
)


def start(tmp_path):
    sock = tmp_path / "s.sock"
    env = {**os.environ, "POLYBRIDGE_ADDR": f"unix://{sock}"}
    proc = subprocess.Popen(
        [sys.executable, "-c", PROVIDER], stdin=subprocess.PIPE, stderr=subprocess.DEVNULL, env=env
    )
    for _ in range(200):
        if sock.exists():
            break
        time.sleep(0.05)
    assert sock.exists(), "provider never listened"
    return proc, f"unix://{sock}"


def test_exits_when_stdin_closes(tmp_path):
    proc, _ = start(tmp_path)
    proc.stdin.close()
    assert proc.wait(timeout=5) == 0


def test_exits_when_stdin_closes_during_a_slow_call(tmp_path):
    proc, addr = start(tmp_path)
    channel = grpc.insecure_channel(addr)
    stub = rpc.ProviderServiceStub(channel)
    req = pb.ReadResourceRequest(type="thing", state=b'{"id":"a"}')
    threading.Thread(target=lambda: _ignore(lambda: stub.ReadResource(req)), daemon=True).start()
    time.sleep(0.5)  # let the call reach the handler
    began = time.monotonic()
    proc.stdin.close()
    assert proc.wait(timeout=10) == 0
    assert time.monotonic() - began < 5
    channel.close()


def _ignore(f):
    with contextlib.suppress(grpc.RpcError):
        f()


def test_exits_on_sigterm(tmp_path):
    # Repeat: the old handler deadlocked only when the signal landed while the
    # main thread held the Event's lock.
    for i in range(5):
        (tmp_path / str(i)).mkdir()
        proc, _ = start(tmp_path / str(i))
        proc.send_signal(signal.SIGTERM)
        assert proc.wait(timeout=5) == 0
        proc.stdin.close()
