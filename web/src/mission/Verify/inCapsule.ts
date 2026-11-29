// inCapsule is a Try it command as you'd paste it anywhere: cd'ing into
// the bundle's capsule first, where there's one, so it runs where the
// bundle means it to.
export function inCapsule(command: string, path?: string): string {
  if (!path) return command;
  return `cd ${shellQuote(path)} && ${command}`;
}

// shellQuote is a word as a POSIX shell reads it back as itself.
function shellQuote(s: string): string {
  if (/^[\w@%+=:,./-]+$/.test(s)) return s;
  return `'${s.replaceAll("'", `'\\''`)}'`;
}
