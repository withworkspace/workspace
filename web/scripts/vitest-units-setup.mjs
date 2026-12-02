// A setup file vitest-units.mjs adds to a run it's asking ws about: it
// notes the files a test file reads without importing them (a fixture
// read with fs), which Vitest's record of the modules it loaded doesn't
// have, and the folders it lists. They're what the test file's pass
// depends on as much as its imports are, so they're handed over on the
// file's task (meta.wsRead and meta.wsListed) for the launcher to name
// among its inputs.
import fs from "node:fs";
import { syncBuiltinESMExports } from "node:module";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { afterAll } from "vitest";

// One pair of sets for the test file being run: a worker that runs
// several, one after another, wraps fs once and points it at each file's
// sets in turn. read is the files it read, listed the folders it listed
// (a test that finds its files by walking the tree depends on what's in
// each folder, not only on the files that were there).
const NOTED = Symbol.for("ws.units.noted");
const WRAPPED = Symbol.for("ws.units.wrapped");
const noted = { read: new Set(), listed: new Set() };
globalThis[NOTED] = noted;

function note(into, file) {
  try {
    if (file instanceof URL) file = fileURLToPath(file);
    else if (Buffer.isBuffer(file)) file = file.toString();
    if (typeof file === "string" && !file.includes("node_modules")) globalThis[NOTED]?.[into].add(resolve(file));
  } catch {
    // not a path this can name: it's not noted
  }
}

function wrap(on, name, into) {
  const was = on[name];
  if (typeof was !== "function") return;
  on[name] = function (file, ...rest) {
    note(into, file);
    return was.call(this, file, ...rest);
  };
}

if (!fs[WRAPPED]) {
  fs[WRAPPED] = true;
  for (const name of ["readFileSync", "readFile", "openSync", "open", "createReadStream", "statSync", "existsSync"]) wrap(fs, name, "read");
  for (const name of ["readFile", "open", "stat"]) wrap(fs.promises, name, "read");
  for (const name of ["readdirSync", "readdir", "opendirSync", "opendir"]) wrap(fs, name, "listed");
  for (const name of ["readdir", "opendir"]) wrap(fs.promises, name, "listed");
  // What's imported by name from node:fs is these, from here on.
  syncBuiltinESMExports();
}

// The hook's first argument is its fixtures; the suite it's on, here the
// test file's own, is the second.
// eslint-disable-next-line no-empty-pattern
afterAll(({}, suite) => {
  const meta = (suite.file ?? suite).meta;
  meta.wsRead = [...noted.read];
  meta.wsListed = [...noted.listed];
});
