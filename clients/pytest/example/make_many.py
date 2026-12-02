"""Makes a bigger suite beside the small one, for timing: python make_many.py [files] [tests per file].

Each test file has a module of its own in app/many, so a change to one
module is a change to one file's tests, and each test sleeps a little, as
a test that does something would.
"""

import sys
from pathlib import Path

files, tests = int(sys.argv[1]) if len(sys.argv) > 1 else 40, int(sys.argv[2]) if len(sys.argv) > 2 else 10
root = Path(__file__).parent
(root / "app" / "many").mkdir(exist_ok=True)
(root / "tests" / "many").mkdir(exist_ok=True)
(root / "app" / "many" / "__init__.py").write_text("")
for n in range(files):
    (root / "app" / "many" / f"mod_{n:03}.py").write_text(f"import time\n\n\ndef work(x):\n    time.sleep(0.05)\n    return x + {n}\n")
    body = f"from app.many.mod_{n:03} import work\n"
    for t in range(tests):
        body += f"\n\ndef test_{t:02}():\n    assert work({t}) == {n + t}\n"
    (root / "tests" / "many" / f"test_m_{n:03}.py").write_text(body)
print(f"{files} test files, {files * tests} tests")
