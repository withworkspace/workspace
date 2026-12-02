# ws units for pytest (a spike)

`ws_units.py` is a pytest plugin that asks ws which tests have passed before
with the same files, in any capsule, and doesn't run those: they're reported
as `REUSED`. `ws unit --help` and MANUAL.md's *Units* say what ws keeps; the
plugin's own docstring says how it finds what a test reads, and what a repo
declares in `[tool.ws-units]` of its `pyproject.toml`.

It needs nothing installed in the repo it runs in. A task's command puts this
folder on `PYTHONPATH` and loads it:

```toml
[run.task.test]
command = "PYTHONPATH=/path/to/clients/pytest pytest -p ws_units -n 4"
```

Outside a task ws runs it does nothing, and nor does it where coverage is
being measured (`--cov`, `coverage run`): every test is run.

`example/` is a small suite to try it on: tests that are pure, tests on a
database cloned for each from a template (built from `migrations/` by another
process, and handed out over a socket), and tests that read a data file.
`python example/make_many.py` adds 400 more, for timing it with xdist.

What it doesn't do yet is in the pull request that added it: it follows files
and not lines, it can't see a connection a C library makes, and it hasn't been
run against a real database server.
