"""ws units for pytest: tests that passed before with the same files aren't run.

A spike. Loaded with `-p ws_units` (it needs nothing installed in the repo:
put this folder on PYTHONPATH), it does nothing unless pytest is inside a
task ws runs, which gives it WS_UNITS and WS_UNITS_BIN (`ws unit --help`).

A unit is a test. What it reads isn't known before it has run once, so ws is
asked twice, as the Vitest client does: `deps:<test>`, keyed by the test's
file, for the lists of files it read in earlier runs; then `<test>`, keyed by
each of those lists with what's known without running it, for a pass.

What a test reads is:

  found by running it   the files whose code ran (and what those import, one
                        level), and the files it opened to read. What ran
                        while a fixture was set up is the fixture's, and so
                        every test's that uses it: a session's fixture is set
                        up once, under whichever test came first.
  known without         its file, the conftests above it, the config and lock
                        files, and what's declared for the fixtures it uses.

Declared, in pyproject.toml, is what running can't find: files read by
another process (migrations a CLI applies), and the variables that matter.

    [tool.ws-units]
    always = ["settings/*.toml"]        # every test's, besides the above
    env = ["APP_REGION"]                # every test's

    [tool.ws-units.fixtures.db]         # tests that use the fixture db
    inputs = ["migrations/**"]
    env = ["DATABASE_URL"]
    connects = true

A test that opens a connection or starts a process, itself or through a
fixture, isn't kept: what it met there is nothing a key can say. `connects`
says the fixture's tests may be kept all the same, because what they meet is
theirs alone and made from the declared inputs (a database cloned from a
template, an image that's pinned).

A test that's reused is reported as passed without being run (`r`, REUSED).

Where coverage is being measured (--cov, or pytest under `coverage run`) it
does nothing: a test that isn't run covers no lines, so the report would be
short of them. Every test is run, and none is kept.

With pytest-xdist every worker collects the tests, asks ws, and replays or
runs the ones it's handed; the controller only reports. So that the run's
units are counted once, the first worker's asking is the one that counts.
Passes are kept as the run goes, a batch at a time, by whichever worker ran
them: a run that's stopped keeps what had passed.
"""

from __future__ import annotations

import ast
import builtins
import glob
import hashlib
import io
import json
import os
import socket
import subprocess
import sys
import time
import tomllib
from importlib import metadata
from pathlib import Path

import pytest

CLIENT = "ws-pytest 1"
LISTS = 3  # how many lists of files are remembered for a test
BATCH, EVERY = 25, 2.0  # passes are kept once there are this many, or it's been this long (seconds)


# --- what a test did: the files its code ran in, the files it opened, and
# --- whether it reached outside the process


class Scope:
    """What happened while one thing ran: a test, or a fixture's setup."""

    def __init__(self):
        self.ran: set[str] = set()
        self.opened: set[str] = set()
        self.reached: str = ""  # how it reached outside the process, if it did

    def add(self, other: "Scope"):
        self.ran |= other.ran
        self.opened |= other.opened
        self.reached = self.reached or other.reached


class Watch:
    """Notes what runs, in the scope on top: scopes nest, a fixture's inside its test's."""

    TOOL = 4  # a sys.monitoring tool of our own (0-2 and 5 have their owners)

    def __init__(self):
        self.scopes: list[Scope] = []
        self.on = False

    def start(self):
        mon = sys.monitoring
        mon.use_tool_id(self.TOOL, "ws-units")
        mon.register_callback(self.TOOL, mon.events.PY_START, self._started)
        mon.set_events(self.TOOL, mon.events.PY_START)
        self.on = True

        opened, connect, connect_ex, popen = builtins.open, socket.socket.connect, socket.socket.connect_ex, subprocess.Popen.__init__
        watch = self

        def open_(file, mode="r", *args, **kwargs):
            if watch.scopes and isinstance(file, (str, os.PathLike)) and not set(str(mode)) & set("wax+"):
                watch.scopes[-1].opened.add(os.fspath(file))
            return opened(file, mode, *args, **kwargs)

        def connect_(sock, *args, **kwargs):
            watch.reach("opens a connection")
            return connect(sock, *args, **kwargs)

        def connect_ex_(sock, *args, **kwargs):
            watch.reach("opens a connection")
            return connect_ex(sock, *args, **kwargs)

        def popen_(proc, *args, **kwargs):
            watch.reach("starts a process")
            return popen(proc, *args, **kwargs)

        builtins.open = io.open = open_
        socket.socket.connect, socket.socket.connect_ex = connect_, connect_ex_
        subprocess.Popen.__init__ = popen_
        self._undo = lambda: (
            setattr(builtins, "open", opened),
            setattr(io, "open", opened),
            setattr(socket.socket, "connect", connect),
            setattr(socket.socket, "connect_ex", connect_ex),
            setattr(subprocess.Popen, "__init__", popen),
        )

    def stop(self):
        if not self.on:
            return
        sys.monitoring.set_events(self.TOOL, 0)
        sys.monitoring.free_tool_id(self.TOOL)
        self._undo()
        self.on = False

    def _started(self, code, _offset):
        if self.scopes:
            self.scopes[-1].ran.add(code.co_filename)
        # Once for this code, until the next scope begins: a test is told
        # which files ran, not how often.
        return sys.monitoring.DISABLE

    def reach(self, how):
        if self.scopes and not self.scopes[-1].reached:
            self.scopes[-1].reached = how

    def push(self) -> Scope:
        scope = Scope()
        self.scopes.append(scope)
        if self.on:
            sys.monitoring.restart_events()  # what ran before is to be seen again, in this scope
        return scope

    def pop(self) -> Scope:
        scope = self.scopes.pop()
        if self.scopes:
            self.scopes[-1].add(scope)
        return scope


# --- the plugin


class Units:
    def __init__(self, config, ws, conf):
        self.config = config
        self.ws = ws
        # Under xdist: a worker asks and runs, and the controller reports.
        worker = getattr(config, "workerinput", None)
        self.worker = worker["workerid"] if worker else ""
        self.controller = not worker and getattr(config.option, "dist", "no") != "no"
        self.counts = self.worker in ("", "gw0")  # whose asking ws counts as the run's
        self.pending: list[str] = []
        self.kept_at = time.monotonic()
        self.seen = {"reused": 0, "run": 0}
        self.cache: dict = {}
        self.root = Path(os.path.realpath(config.rootpath))
        self.conf = conf
        self.watch = Watch()
        self.files: list[str] = []
        self.place: dict[str, int] = {}
        self.imports: dict[str, list[str]] = {}
        self.reused: dict[str, str] = {}  # test -> the run it passed in
        self.asked: dict[str, list[tuple[list[str], str]]] = {}  # test -> the lists it was asked under, with their keys
        self.lists: dict[str, list[list[str]]] = {}
        self.items: dict[str, pytest.Item] = {}
        self.did: dict[str, Scope] = {}
        self.fixtures: dict[object, Scope] = {}
        self.outcomes: dict[str, set[str]] = {}
        self.said: list[str] = []
        self.off = ""  # why ws isn't asked after all

    # paths

    def at(self, path) -> int:
        whole = str(path) if os.path.isabs(str(path)) else str(self.root / path)
        if whole not in self.place:
            self.place[whole] = len(self.files)
            self.files.append(whole)
        return self.place[whole]

    def ours(self, path: str) -> str | None:
        """path from the root, if it's a file of the repo's own: not one that's installed, or made up."""
        if not path or path.startswith("<"):
            return None
        real = os.path.realpath(path)
        if "site-packages" in real or real.startswith(os.path.realpath(sys.prefix) + os.sep):
            return None
        try:
            rel = Path(real).relative_to(self.root)
        except ValueError:
            return None
        return rel.as_posix() if os.path.isfile(real) else None

    def named(self, patterns) -> list[str]:
        """The files the patterns name now, from the root: a new file is one more."""
        key = ("named", tuple(patterns or []))
        if key not in self.cache:
            self.cache[key] = self.named_now(patterns)
        return self.cache[key]

    def named_now(self, patterns) -> list[str]:
        out = set()
        for pattern in patterns or []:
            for hit in glob.glob(pattern, root_dir=self.root, recursive=True):
                if (self.root / hit).is_file():
                    out.add(Path(hit).as_posix())
        return sorted(out)

    def imported_by(self, rel: str) -> list[str]:
        """The repo's files that the file at rel imports, by what its source says: one level.

        A module that's only read from (its constants) runs no code when a
        test does, so it's found by who imports it.
        """
        if rel in self.imports:
            return self.imports[rel]
        found: set[str] = set()
        self.imports[rel] = []
        path = self.root / rel
        if path.suffix != ".py":
            return []
        try:
            tree = ast.parse(path.read_bytes())
        except (OSError, SyntaxError):
            return []
        here = self.module_of(str(path))
        package = here.rpartition(".")[0] if here and not path.name == "__init__.py" else here or ""
        names: list[str] = []
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                names += [a.name for a in node.names]
            elif isinstance(node, ast.ImportFrom):
                base = node.module or ""
                if node.level:
                    parts = package.split(".") if package else []
                    parts = parts[: len(parts) - (node.level - 1)] if node.level > 1 else parts
                    base = ".".join(parts + ([base] if base else []))
                names += [base] + [f"{base}.{a.name}" for a in node.names]
        for name in names:
            module = sys.modules.get(name)
            file = getattr(module, "__file__", None)
            if file and (ours := self.ours(file)) and ours != rel:
                found.add(ours)
        self.imports[rel] = sorted(found)
        return self.imports[rel]

    def module_of(self, path: str) -> str:
        if not hasattr(self, "_modules"):
            self._modules = {os.path.realpath(m.__file__): n for n, m in list(sys.modules.items()) if getattr(m, "__file__", None)}
        return self._modules.get(os.path.realpath(path), "")

    # what's known of a test without running it

    def fixtures_of(self, item) -> dict:
        info = getattr(item, "_fixtureinfo", None)
        return {name: defs[-1] for name, defs in (info.name2fixturedefs.items() if info else []) if defs}

    def declared(self, item) -> dict:
        """What's declared for the fixtures a test uses: its inputs, its variables, whether it may connect."""
        names = tuple(sorted(self.fixtures_of(item)))
        if ("declared", names) not in self.cache:
            self.cache["declared", names] = self.declared_for(names)
        return self.cache["declared", names]

    def declared_for(self, names) -> dict:
        out = {"inputs": [], "env": [], "connects": False}
        for name in names:
            said = self.conf.get("fixtures", {}).get(name)
            if said:
                out["inputs"] += said.get("inputs", [])
                out["env"] += said.get("env", [])
                out["connects"] = out["connects"] or bool(said.get("connects"))
        return out

    def known(self, item) -> list[str]:
        key = ("known", str(item.path), tuple(sorted(self.fixtures_of(item))))
        if key not in self.cache:
            self.cache[key] = self.known_of(item)
        return self.cache[key]

    def known_of(self, item) -> list[str]:
        home = Path(os.path.realpath(item.path))
        conftests = [d / "conftest.py" for d in [home.parent, *home.parent.parents] if self.root in [d, *d.parents]]
        mine = [self.ours(str(home))] + [self.ours(str(c)) for c in conftests if c.is_file()]
        mine = [f for f in mine if f]
        always = self.named(["pyproject.toml", "pytest.ini", "setup.cfg", "tox.ini", "uv.lock", "poetry.lock", "Pipfile.lock", "requirements*.txt"])
        always += self.named(self.conf.get("always"))
        return sorted({*mine, *[i for f in mine for i in self.imported_by(f)], *always, *self.named(self.declared(item)["inputs"])})

    def salt(self) -> str:
        if not hasattr(self, "_salt"):
            self._salt = self.salted()
        return self._salt

    def salted(self) -> str:
        installed = sorted(f"{d.metadata['Name']}=={d.version}" for d in metadata.distributions())
        env = [f"{n}={os.environ.get(n, '')}" for n in sorted(self.conf.get("env", []))]
        return "; ".join(
            [CLIENT, f"python {sys.version.split()[0]}", f"pytest {pytest.__version__}", sys.platform]
            + [f"installed {hashlib.sha256(chr(10).join(installed).encode()).hexdigest()[:16]}"]
            + env
        )

    def unit(self, item, files: list[str]) -> dict:
        env = sorted(set(self.declared(item)["env"]))
        unit = {"id": item.nodeid, "inputs": sorted({self.at(f) for f in [*self.known(item), *files]})}
        if env:
            unit["salt"] = "; ".join(f"{n}={os.environ.get(n, '')}" for n in env)
        return unit

    def ask(self, verb: str, units: list[dict]):
        if not units:
            return []
        try:
            out = subprocess.run(
                [self.ws, "unit", verb],
                input=json.dumps({"salt": self.salt(), "files": self.files, "units": units}),
                capture_output=True,
                text=True,
                timeout=60,
            )
        except (OSError, subprocess.SubprocessError) as e:
            self.off = f"ws couldn't be asked ({e})"
            return None
        if out.returncode != 0:
            self.off = (out.stderr or "ws unit failed").strip()
            return None
        return json.loads(out.stdout)["units"]

    # collection: which tests have passed before with the same files

    @pytest.hookimpl(trylast=True)
    def pytest_collection_modifyitems(self, session, config, items):
        self.items = {item.nodeid: item for item in items}
        aside = {} if self.counts else {"aside": True}  # another worker's asking is the one counted
        home = lambda item: self.at(os.path.realpath(item.path))  # noqa: E731
        hints = self.ask("lookup", [{"id": f"deps:{i.nodeid}", "inputs": [home(i)], "aside": True} for i in items])
        if hints is None:
            return
        tries = []
        for item, hint in zip(items, hints):
            lists = hint["value"].get("lists", []) if hint["hit"] and isinstance(hint.get("value"), dict) else []
            self.lists[item.nodeid] = lists
            # One with no list yet is asked about as reading nothing more,
            # so that it's counted: a miss, unless that's so.
            tries += [(item, files) for files in (lists or [[]])]
        found = self.ask("lookup", [{**self.unit(item, files), **aside} for item, files in tries])
        if found is None:
            self.reused.clear()
            return
        for (item, files), answer in zip(tries, found):
            if answer["hit"]:
                self.reused.setdefault(item.nodeid, answer.get("from", ""))
            if answer.get("key"):
                self.asked.setdefault(item.nodeid, []).append((files, answer["key"]))
        self.watch.start()

    def pytest_report_collectionfinish(self, config, items):
        if self.controller:
            return None  # its workers ask: what they found is said at the end
        if self.off:
            return f"units: {self.off}: every test is run"
        return f"units: {len(items)} tests, {len(self.reused)} passed before with the same files, {len(items) - len(self.reused)} to run"

    # a test that passed before is reported as passed, and not run

    @pytest.hookimpl(tryfirst=True)
    def pytest_runtest_protocol(self, item, nextitem):
        if item.nodeid not in self.reused:
            return None
        hook = item.ihook
        hook.pytest_runtest_logstart(nodeid=item.nodeid, location=item.location)
        for when in ("setup", "call", "teardown"):
            report = pytest.TestReport(
                nodeid=item.nodeid,
                location=item.location,
                keywords={k: 1 for k in item.keywords},
                outcome="passed",
                longrepr=None,
                when=when,
                ws_reused=self.reused[item.nodeid] or "an earlier run",  # goes with the report to xdist's controller
            )
            hook.pytest_runtest_logreport(report=report)
        hook.pytest_runtest_logfinish(nodeid=item.nodeid, location=item.location)
        # What the tests before it set up and the next doesn't need is torn
        # down, as it would be after a test that ran.
        item.session._setupstate.teardown_exact(nextitem)
        return True

    @pytest.hookimpl(tryfirst=True)
    def pytest_report_teststatus(self, report, config):
        if getattr(report, "ws_reused", None) is None:
            return None
        if report.when != "call":
            return "", "", ""
        return "reused", "r", ("REUSED", {"cyan": True})

    # a test that's run: what it did, and what its fixtures did

    @pytest.hookimpl(wrapper=True)
    def pytest_fixture_setup(self, fixturedef, request):
        if not self.watch.on:
            return (yield)
        self.watch.push()
        try:
            return (yield)
        finally:
            self.fixtures[fixturedef] = self.watch.pop()

    def pytest_runtest_logreport(self, report):
        if report.when == "call":
            self.seen["reused" if getattr(report, "ws_reused", None) is not None else "run"] += 1
        if getattr(report, "ws_reused", None) is None:
            self.outcomes.setdefault(report.nodeid, set()).add("xfail" if hasattr(report, "wasxfail") else report.outcome)

    def ran(self, nodeid: str, did: Scope):
        """A test has been run: it's kept with the next batch, if it passed."""
        self.did[nodeid] = did
        self.pending.append(nodeid)
        if len(self.pending) >= BATCH or time.monotonic() - self.kept_at > EVERY:
            self.keep()

    # the tests that passed are kept, each under what it read

    def keep(self):
        pending, self.pending, self.kept_at = self.pending, [], time.monotonic()
        if self.off:
            return
        keep = []
        for nodeid in pending:
            item, did = self.items.get(nodeid), self.did.pop(nodeid)
            if item is None or self.outcomes.get(nodeid) != {"passed"}:
                continue
            # A fixture set up under an earlier test is this one's too.
            for fixturedef in self.fixtures_of(item).values():
                if fixturedef in self.fixtures:
                    did.add(self.fixtures[fixturedef])
            if did.reached and not self.declared(item)["connects"]:
                self.said.append(f"{nodeid} {did.reached}, so it isn't kept")
                continue
            ran = {f for f in map(self.ours, did.ran) if f}
            home = self.ours(str(item.path))
            files = sorted(({*ran, *[i for f in ran for i in self.imported_by(f)], *[f for f in map(self.ours, did.opened) if f]}) - {home})
            before = next((key for was, key in self.asked.get(nodeid, []) if sorted(was) == files), None)
            unit = self.unit(item, files)
            if before:
                unit["key"] = before  # kept only if its files are as they were when it was asked about
            keep.append(unit)
            lists = [files] + [was for was in self.lists.get(nodeid, []) if sorted(was) != files]
            keep.append({"id": f"deps:{nodeid}", "inputs": [self.at(os.path.realpath(item.path))], "aside": True, "value": {"lists": lists[:LISTS]}})
        for answer in self.ask("keep", keep) or []:
            if not answer["kept"]:
                self.said.append(f"{answer['id']} wasn't kept: {answer.get('why', '')}")

    def pytest_sessionfinish(self, session):
        self.watch.stop()
        self.keep()
        if self.worker:
            # A worker has no terminal: what it has to say goes to the controller.
            self.config.workeroutput["ws_units"] = {"said": self.said, "off": self.off}

    @pytest.hookimpl(optionalhook=True)
    def pytest_testnodedown(self, node, error):
        told = getattr(node, "workeroutput", {}).get("ws_units", {})
        self.said += told.get("said", [])
        self.off = self.off or told.get("off", "")

    def pytest_terminal_summary(self, terminalreporter):
        if self.off:
            terminalreporter.write_line(f"units: {self.off}: every test was run")
        elif self.controller:
            total = self.seen["reused"] + self.seen["run"]
            terminalreporter.write_line(f"units: {total} tests, {self.seen['reused']} passed before with the same files, {self.seen['run']} run")
        for line in self.said:
            terminalreporter.write_line(f"units: {line}")


class Watched:
    """Around a test that's run, what it did is noted. (A plugin has one
    pytest_runtest_protocol: Units' own answers for a test that isn't run.)"""

    def __init__(self, units: Units):
        self.units = units

    @pytest.hookimpl(wrapper=True)
    def pytest_runtest_protocol(self, item, nextitem):
        units = self.units
        if not units.watch.on or item.nodeid in units.reused:
            return (yield)
        units.watch.push()
        try:
            return (yield)
        finally:
            units.ran(item.nodeid, units.watch.pop())


def measuring_coverage(config) -> str:
    """How coverage is being measured in this run, "" where it isn't."""
    if config.pluginmanager.hasplugin("_cov"):
        return "--cov"  # pytest-cov, which registers itself only where it's asked to measure
    if getattr(config, "workerinput", {}).get("ws_units_coverage"):
        return config.workerinput["ws_units_coverage"]  # the controller's is: its workers measure for it
    coverage = sys.modules.get("coverage")
    if coverage is not None and coverage.Coverage.current() is not None:
        return "coverage run"
    if hasattr(sys, "monitoring") and sys.monitoring.get_tool(sys.monitoring.COVERAGE_ID):
        return "a coverage tool"
    return ""


class Off:
    """Says why units are off for this run, once, at its end."""

    def __init__(self, why: str):
        self.why = why

    def pytest_terminal_summary(self, terminalreporter, config):
        if not hasattr(config, "workerinput"):
            terminalreporter.write_line(f"units: {self.why}: every test was run, and none is kept")

    @pytest.hookimpl(optionalhook=True)
    def pytest_configure_node(self, node):
        node.workerinput["ws_units_coverage"] = self.why.split(" is measuring")[0]


def pytest_configure(config):
    ws, run = os.environ.get("WS_UNITS_BIN"), os.environ.get("WS_UNITS")
    if not ws or not run or not hasattr(sys, "monitoring"):
        return  # not in a ws run (or a Python too old to watch what runs): pytest as it is
    if how := measuring_coverage(config):
        config.pluginmanager.register(Off(f"{how} is measuring coverage"), "ws-units-off")
        return
    conf = {}
    try:
        with open(Path(config.rootpath) / "pyproject.toml", "rb") as f:
            conf = tomllib.load(f).get("tool", {}).get("ws-units", {})
    except (OSError, tomllib.TOMLDecodeError):
        pass
    units = Units(config, ws, conf)
    config.pluginmanager.register(units, "ws-units")
    config.pluginmanager.register(Watched(units), "ws-units-watched")
