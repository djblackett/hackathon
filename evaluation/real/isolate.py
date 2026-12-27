"""Linux x86-64. Restrict the worker and all its descendants before exec."""

import ctypes as c
import os
import platform
import resource
import signal
import subprocess
import tempfile
from pathlib import Path


def restrict():
    if platform.machine() != "x86_64":
        raise RuntimeError("requires x86-64 Linux")
    libc = c.CDLL(None, use_errno=True)
    sec = c.CDLL("libseccomp.so.2")
    if libc.prctl(38, 1, 0, 0, 0) or libc.syscall(444, 0, 0, 1) < 3:
        raise RuntimeError("no Landlock")
    rights = c.c_uint64(0x7FFF)
    fd = libc.syscall(444, c.byref(rights), 8, 0)
    directory = os.open(".", os.O_PATH)
    rule = (c.c_uint64 * 2)(rights.value, directory)
    if fd < 0 or libc.syscall(445, fd, 1, c.byref(rule), 0):
        raise RuntimeError("filesystem restriction failed")
    # CLI parser workers open the null device for unused streams.
    null = os.open("/dev/null", os.O_PATH)
    rule = (c.c_uint64 * 2)(6, null)
    if libc.syscall(445, fd, 1, c.byref(rule), 0) or libc.syscall(446, fd, 0):
        raise RuntimeError("Landlock failed")
    os.close(null)
    os.close(directory)
    os.close(fd)
    sec.seccomp_init.restype = c.c_void_p
    ctx = c.c_void_p(sec.seccomp_init(0x7FFF0000))
    for (
        name
    ) in b"socket socketpair connect ptrace process_vm_writev process_vm_readv io_uring_setup setsid".split():
        if sec.seccomp_rule_add(ctx, 0x50001, sec.seccomp_syscall_resolve_name(name), 0):
            raise RuntimeError("seccomp rule failed")
    if sec.seccomp_load(ctx):
        raise RuntimeError("seccomp failed")
    for key, limit in [
        (resource.RLIMIT_CPU, 12),
        (resource.RLIMIT_AS, 2 << 30),
        (resource.RLIMIT_FSIZE, 8 << 20),
        (resource.RLIMIT_CORE, 0),
    ]:
        resource.setrlimit(key, (limit, limit))


def run(binary, data, suffix="", args=(), output="stdout", base="000000"):
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        (root / "in").mkdir()
        (root / "in" / (base + suffix)).write_bytes(data)
        (root / "worker").write_bytes(binary)
        (root / "worker").chmod(0o500)
        with (root / "stdout").open("wb") as out, subprocess.Popen(
            ["./worker", *args],
            cwd=root,
            start_new_session=True,
            preexec_fn=restrict,
            env=dict(PATH="", HOME=tmp, M2_PROBE="1", GOMEMLIMIT="256MiB", GOMAXPROCS="2"),
            stdin=subprocess.DEVNULL,
            stdout=out,
            stderr=subprocess.DEVNULL,
        ) as p:
            try:
                p.wait(timeout=20)
            finally:
                if p.poll() is None:
                    os.killpg(p.pid, signal.SIGKILL)
                    p.wait()
        if p.returncode or not (root / output).is_file() or (root / output).is_symlink():
            raise ValueError("worker failed")
        return (root / output).read_bytes()
