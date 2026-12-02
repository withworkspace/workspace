// The web UI's tests, as `vitest run` runs them, but for the test files ws
// says have passed before with the same files: those aren't run.
//
//   node scripts/vitest-units.mjs [test file filters…]
//
// It's a client of ws's units (`ws unit --help`), and only inside a task
// ws runs, which gives it WS_UNITS and WS_UNITS_BIN. Run by hand, or with
// anything else on the command line (--coverage, a reporter), or where
// coverage is on in the config, or where ws can't be asked, it's `vitest
// run` and nothing more: a test file that isn't run covers no lines, so a
// coverage report would be short of them.
//
// A unit is a test file. What it reads is the modules it loaded the last
// time it ran, which Vitest records (experimental.recordDependencies), and
// the files it read without importing them (a fixture read with fs),
// which vitest-units-setup.mjs notes. Neither is known before a file has
// run once. So ws is asked twice:
//
//   1. deps:<file>, keyed by the test file alone, for the lists of modules
//      it loaded in earlier runs (a few: capsules can differ);
//   2. <file>, keyed by each of those lists with the config, for a pass.
//
// A list from another capsule that isn't right here only costs a miss: a
// pass is kept under every file the run that made it loaded.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, readdirSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, isAbsolute, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

const CLIENT = "ws-vitest 1";
// How many lists of modules are remembered for a test file.
const LISTS = 3;

const args = process.argv.slice(2);
const ws = process.env.WS_UNITS_BIN;
const asked = Boolean(ws && process.env.WS_UNITS) && !args.some((a) => a.startsWith("-"));

/** `vitest run`, as it would be without this: its status is ours. */
function plain() {
  const bin = join(createRequire(import.meta.url).resolve("vitest/package.json"), "..", "vitest.mjs");
  const out = spawnSync(process.execPath, [bin, "run", ...args], { stdio: "inherit" });
  process.exit(out.status ?? 1);
}

/** Asks ws (lookup or keep): its answers in the units' order, or null where it couldn't be asked. */
function ask(verb, salt, files, units) {
  const out = spawnSync(ws, ["unit", verb], {
    input: JSON.stringify({ salt, files, units }),
    encoding: "utf8",
    maxBuffer: 1 << 28,
    timeout: 60_000,
  });
  if (out.status !== 0) {
    console.error(`units: ${(out.stderr || String(out.error ?? "ws unit failed")).trim()}`);
    return null;
  }
  return JSON.parse(out.stdout).units;
}

if (!asked) plain();

// The setup file that notes what each test file reads, after the config's own.
const setup = join(dirname(fileURLToPath(import.meta.url)), "vitest-units-setup.mjs");
const withSetup = { name: "ws-units-setup", config: () => ({ test: { setupFiles: [setup] } }) };

const { createVitest } = await import("vitest/node");
const vitest = await createVitest("test", { watch: false, experimental: { recordDependencies: true } }, { plugins: [withSetup] });
const root = vitest.config.root;
if (vitest.config.coverage?.enabled) {
  console.log("units: coverage is being measured, so every test file is run, and none is kept");
  await vitest.close();
  plain();
}
// The repo's top: what a test reads outside it (a temp file) isn't the
// repo's to change, and ws couldn't say what it is.
const top = spawnSync("git", ["rev-parse", "--show-toplevel"], { cwd: root, encoding: "utf8" }).stdout?.trim() || root;
const inRepo = (file) => file.startsWith(top + sep) && !file.includes(`${sep}.git${sep}`);
const isFile = (file) => {
  try {
    return statSync(file).isFile();
  } catch {
    return false;
  }
};
const specs = await vitest.globTestSpecifications(args);
if (specs.length === 0) {
  await vitest.close();
  plain(); // says there are none, as vitest does
}

// Files are named once, and a unit's inputs are places in the list.
const files = [];
const place = new Map();
const at = (file) => {
  const whole = isAbsolute(file) ? file : resolve(root, file);
  if (!place.has(whole)) place.set(whole, files.push(whole) - 1);
  return place.get(whole);
};
const fromRoot = (file) => relative(root, file);
const idOf = (spec) => (spec.project.name ? `${spec.project.name}|` : "") + fromRoot(spec.moduleId);

// What every test file's pass depends on besides what it loads: the
// config and what it imports, what's installed, and the setup files.
const always = [
  vitest.vite.config.configFile,
  ...(vitest.vite.config.configFileDependencies ?? []),
  ...["package.json", "pnpm-lock.yaml", "package-lock.json", "yarn.lock"].map((f) => join(root, f)),
  ...readdirSync(root).filter((f) => /^tsconfig.*\.json$/.test(f)).map((f) => join(root, f)),
  ...specs.flatMap((s) => [...s.project.config.setupFiles, ...s.project.config.globalSetup]),
]
  .filter((f) => f && existsSync(f))
  .map(at);
const salt = `${CLIENT}; vitest ${vitest.version}; node ${process.versions.node.split(".")[0]}; ${process.platform} ${process.arch}`;
// A list names files, and folders (ending in /) for what's in them: a
// folder isn't a file ws can read, so what it holds now, by name, is the
// unit's salt.
const isFolder = (f) => f.endsWith("/");
const inputsOf = (spec, list) => [...new Set([...always, at(spec.moduleId), ...list.filter((f) => !isFolder(f)).map(at)])];
const holds = new Map();
function saltOf(list) {
  const folders = list.filter(isFolder);
  if (folders.length === 0) return undefined;
  const h = createHash("sha256");
  for (const f of folders) {
    if (!holds.has(f)) {
      let names = "absent";
      try {
        names = readdirSync(resolve(root, f)).sort().join("\0");
      } catch {
        // not there now: that's what it holds
      }
      holds.set(f, names);
    }
    h.update(`${f}\n${holds.get(f)}\n`);
  }
  return `folders ${h.digest("hex").slice(0, 32)}`;
}
const unitOf = (spec, list) => ({ id: idOf(spec), inputs: inputsOf(spec, list), salt: saltOf(list) });

// 1. The lists of modules each test file loaded before.
const hints = ask("lookup", salt, files, specs.map((s) => ({ id: `deps:${idOf(s)}`, inputs: [at(s.moduleId)], aside: true })));
if (!hints) {
  await vitest.close();
  plain();
}
const listsOf = specs.map((_, i) => (hints[i].hit && Array.isArray(hints[i].value?.lists) ? hints[i].value.lists : []));

// 2. A pass under any of them. One with no list yet is asked about as
// loading nothing, which is a miss unless that's so: it's still one of
// the run's units, to be counted.
const tries = specs.flatMap((s, i) =>
  (listsOf[i].length ? listsOf[i] : [[]]).map((list) => ({ spec: i, list, unit: unitOf(s, list) })),
);
const found = ask("lookup", salt, files, tries.map((t) => t.unit));
if (!found) {
  await vitest.close();
  plain();
}
const reused = new Map(); // spec → the run it passed in
const keyOf = new Map(); // spec → the lists it was asked under, each with its key
tries.forEach((t, n) => {
  if (found[n].hit && !reused.has(t.spec)) reused.set(t.spec, found[n].from);
  if (found[n].key) keyOf.set(t.spec, [...(keyOf.get(t.spec) ?? []), { list: t.list, key: found[n].key }]);
});
const toRun = specs.filter((_, i) => !reused.has(i));
console.log(`units: ${specs.length} test files, ${reused.size} passed before with the same files, ${toRun.length} to run`);

let failed = false;
if (toRun.length > 0) {
  await vitest.standalone();
  const result = await vitest.runTestSpecifications(toRun, toRun.length === specs.length);
  failed = result.unhandledErrors.length > 0 || toRun.some((s) => !s.testModule?.ok());

  // Those that passed are kept, each under what it loaded this time, with
  // that list remembered for the next to ask.
  const same = (a, b) => a.length === b.length && a.every((f, i) => f === b[i]);
  const keep = [];
  holds.clear(); // what a folder holds is read again: the run may have added to it
  specs.forEach((spec, i) => {
    if (reused.has(i) || !spec.testModule?.ok() || spec.testModule.state() !== "passed") return;
    const record = vitest.cache._dependencies?.get(spec.project);
    const loaded = record?.files.get(fromRoot(spec.moduleId));
    if (!loaded) return; // nothing recorded (a partial run): it's run again
    const meta = spec.testModule.meta();
    const alsoRead = (meta.wsRead ?? []).filter((f) => inRepo(f) && isFile(f));
    const listed = (meta.wsListed ?? []).filter(inRepo).map((f) => `${fromRoot(f)}/`);
    const list = [...new Set([...loaded.map((n) => record.modules[n]), ...alsoRead].map(fromRoot).concat(listed))]
      .filter((f) => f !== fromRoot(spec.moduleId))
      .sort();
    // The key it was asked under, where it loaded what that list says: ws
    // then keeps it only if those files are as they were when it was asked.
    const before = (keyOf.get(i) ?? []).find((k) => same([...k.list].sort(), list));
    const d = spec.testModule.diagnostic();
    keep.push({
      ...unitOf(spec, list),
      key: before?.key,
      value: { tests: [...spec.testModule.children.allTests()].length, took: Math.round(d.duration) },
    });
    const lists = [list, ...listsOf[i].filter((l) => !same([...l].sort(), list))].slice(0, LISTS);
    keep.push({ id: `deps:${idOf(spec)}`, inputs: [at(spec.moduleId)], value: { lists }, aside: true });
  });
  const kept = keep.length ? ask("keep", salt, files, keep) : [];
  for (const k of kept ?? []) {
    if (!k.kept) console.error(`units: ${k.id} wasn't kept: ${k.why}`);
  }
}
await vitest.close();
process.exit(failed ? 1 : 0);
