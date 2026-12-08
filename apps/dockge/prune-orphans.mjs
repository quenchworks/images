// Deletes every installed package that nothing reachable from the root package.json requires, using node's
// lookup (nearest node_modules first). The recipe removes node-pre-gyp, tar 6 and node-gyp by hand; their own
// dependencies (rimraf, glob 7, npmlog, ...) stay behind as orphans, and the scanner reads every package.json.
// Usage: node prune-orphans.mjs <app dir>   (prints what it removed)
import fs from "node:fs";
import path from "node:path";

const root = path.resolve(process.argv[2] ?? ".");
const read = (dir) => JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"));
const deps = (pkg) => Object.keys({ ...pkg.dependencies, ...pkg.optionalDependencies, ...pkg.peerDependencies });

// every package dir under node_modules, nested ones included
const all = [];
const walk = (nm) => {
  if (!fs.existsSync(nm)) return;
  for (const e of fs.readdirSync(nm)) {
    if (e.startsWith(".")) continue;
    const names = e.startsWith("@") ? fs.readdirSync(path.join(nm, e)).map((s) => path.join(e, s)) : [e];
    for (const n of names) {
      const dir = path.join(nm, n);
      if (!fs.existsSync(path.join(dir, "package.json"))) continue;
      all.push(dir);
      walk(path.join(dir, "node_modules"));
    }
  }
};
walk(path.join(root, "node_modules"));

// resolve name from dir the way node does: dir/node_modules, then each parent's node_modules up to root
const resolve = (from, name) => {
  for (let d = from; d.startsWith(root); d = path.dirname(d)) {
    const c = path.join(d, "node_modules", name);
    if (fs.existsSync(path.join(c, "package.json"))) return c;
    if (d === root) break;
  }
  return null;
};

const seen = new Set();
const queue = [root];
while (queue.length) {
  const dir = queue.pop();
  for (const name of deps(read(dir))) {
    const hit = resolve(dir, name);
    if (hit && !seen.has(hit)) { seen.add(hit); queue.push(hit); }
  }
}

// deepest first, so a removed parent never hides a nested path still to check
for (const dir of all.sort((a, b) => b.length - a.length)) {
  if (seen.has(dir) || !fs.existsSync(dir)) continue;
  fs.rmSync(dir, { recursive: true, force: true });
  console.log("pruned", path.relative(root, dir));
}
