// Upstream runs the backend with tsx, which resolves extensionless subpaths such as "dayjs/plugin/utc".
// The esbuild ESM bundle keeps them as written and plain Node ESM refuses them. This adds ".js" where
// only the file form exists, then fails the build if any bare specifier in the output still does not resolve.
// Usage: node fix-specifiers.mjs <app dir> <bundled .js files...>
import fs from "node:fs";
import path from "node:path";
import { isBuiltin } from "node:module";

const [root, ...files] = process.argv.slice(2);
const has = (p) => fs.existsSync(path.join(root, "node_modules", p));
const spec = /(\bfrom\s*|\bimport\s*\(?\s*)(["'])([a-z@][^"']*)\2/g;
let bad = 0;
for (const f of files) {
  const src = fs.readFileSync(f, "utf8").replace(spec, (m, kw, q, s) => {
    const sub = s.startsWith("@") ? s.split("/").slice(2) : s.split("/").slice(1);
    if (sub.length && !path.extname(s) && !has(s + "/package.json") && has(s + ".js")) s += ".js";
    return kw + q + s + q;
  });
  fs.writeFileSync(f, src);
  // resolves from this script's directory: run it from the app dir, whose node_modules ships
  for (const [, , , s] of src.matchAll(spec)) {
    if (isBuiltin(s)) continue;
    try { import.meta.resolve(s); } catch { console.error(`${f}: cannot resolve ${s}`); bad++; }
  }
}
if (bad) process.exit(1);
