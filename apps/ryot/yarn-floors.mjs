// yarn resolutions for every lockfile entry below a fixed version on the same major (0.x: same minor)
import fs from "node:fs";
const want = {
  "@babel/runtime": "7.29.17", "@conform-to/dom": "1.21.4", "@conform-to/react": "1.21.4", "@conform-to/zod": "1.21.4",
  "@react-router/dev": "7.18.7", "@react-router/fs-routes": "7.18.7", "@react-router/node": "7.18.7", "react-router": "7.18.7",
  "express": "4.22.3", "body-parser": "1.20.9", "qs": "6.17.1", "path-to-regexp": "0.1.13", "proxy-addr": "2.0.8",
  "compression": "1.8.2", "morgan": "1.12.1", "js-cookie": "3.0.8", "lodash": "4.18.1", "nanoid": "3.3.20",
  "picomatch": "2.3.2", "source-map-js": "1.3.0", "postcss": "8.5.34", "uuid": "13.0.2", "brace-expansion": "2.1.8",
  "minimatch": "9.0.9", "es-toolkit": "1.53.1",
};
const v = (s) => s.split(".").map(Number);
const line = (a) => (a[0] === 0 ? `0.${a[1]}` : `${a[0]}`);
const lower = (a, b) => { for (let i = 0; i < 3; i++) if (a[i] !== b[i]) return a[i] < b[i]; return false; };
const res = {};
for (const block of fs.readFileSync("yarn.lock", "utf8").split("\n\n")) {
  const head = block.match(/^"?([^\n]+?)"?:\n/), ver = block.match(/\n  version: ([0-9.]+)\n/);
  if (!head || !ver) continue;
  for (const d of head[1].split(", ")) {
    const m = d.match(/^(@?[^@]+)@npm:/);
    if (!m || !(m[1] in want)) continue;
    const have = v(ver[1]), fix = v(want[m[1]]);
    if (line(have) === line(fix) && lower(have, fix)) res[d] = want[m[1]];
  }
}
const p = JSON.parse(fs.readFileSync("package.json", "utf8"));
p.resolutions = { ...p.resolutions, ...res };
fs.writeFileSync("package.json", JSON.stringify(p, null, "\t") + "\n");
console.log(`floors: ${Object.keys(res).length} resolutions`);
