// Homarr launcher for the shell-free image: the job of upstream's run.sh without bash, openssl or envsubst.
// Runs the migrations, then nginx (7575), Valkey (unless REDIS_IS_EXTERNAL=true) and the Next server; if any of
// them exits, the rest are stopped and the container exits so the orchestrator restarts it.
import { spawn, spawnSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";

const env = process.env;
const app = "/app";
const data = "/appdata";
for (const d of ["db", "redis", "trusted-certificates"]) mkdirSync(`${data}/${d}`, { recursive: true });

// Upstream makes AUTH_SECRET per start, which logs everyone out on a restart; keep one on the volume instead.
function secret(name, make) {
  if (env[name]) return;
  const file = `${data}/.${name.toLowerCase()}`;
  if (!existsSync(file)) writeFileSync(file, make(), { mode: 0o600 });
  env[name] = readFileSync(file, "utf8").trim();
}
secret("AUTH_SECRET", () => randomBytes(32).toString("base64"));
secret("SECRET_ENCRYPTION_KEY", () => randomBytes(32).toString("hex"));

if (env.DB_MIGRATIONS_DISABLED !== "true") {
  const dir = `${app}/db/migrations/${env.DB_DIALECT}`;
  const r = spawnSync("node", [`${dir}/migrate.cjs`, dir], {
    stdio: "inherit",
    env: { ...env, DISABLE_REDIS_LOGS: "true" },
  });
  if (r.status !== 0) {
    console.error("ERROR: DB migrations failed, aborting startup");
    process.exit(1);
  }
}

env.HOMARR_REQUEST_IDENTITY_SECRET = randomBytes(32).toString("hex");
const proxies = spawnSync("node", [`${app}/scripts/trusted-proxies.mjs`], { env, encoding: "utf8" });
if (proxies.status !== 0) {
  process.stderr.write(proxies.stderr);
  process.exit(1);
}
let ipv6 = false;
try {
  ipv6 = env.HOMARR_DISABLE_IPV6 !== "true" && /\S/.test(readFileSync("/proc/net/if_inet6", "utf8"));
} catch {}
const vars = {
  NGINX_USER: "",
  NGINX_LISTEN_IPV6: ipv6 ? "listen [::]:7575;" : "",
  NGINX_TRUSTED_PROXIES: proxies.stdout,
  HOMARR_REQUEST_IDENTITY_SECRET: env.HOMARR_REQUEST_IDENTITY_SECRET,
  // the template's one hook inside http {}: keep every nginx write under /tmp (read-only root)
  NGINX_PROXY_TEMP_DIRECTIVE: ["client_body", "proxy", "fastcgi", "uwsgi", "scgi"]
    .map((t) => `${t}_temp_path /tmp/nginx/${t};`)
    .concat("access_log /dev/stdout;")
    .join(" "),
};
let conf = readFileSync(`${app}/nginx.conf.template`, "utf8").replace(/\$\{(\w+)\}/g, (m, k) => (k in vars ? vars[k] : m));
// Native TLS: with a PEM pair, nginx serves HTTPS instead of HTTP on 7575 and tells Next the request was https.
if (env.HOMARR_TLS_CERT && env.HOMARR_TLS_KEY) {
  const tls = `ssl; ssl_certificate ${env.HOMARR_TLS_CERT}; ssl_certificate_key ${env.HOMARR_TLS_KEY}; ssl_protocols TLSv1.2 TLSv1.3;`;
  conf = conf
    .replace("listen 7575;", `listen 7575 ${tls}`)
    .replace("listen [::]:7575;", "listen [::]:7575 ssl;")
    .replace("X-Forwarded-Proto $http_x_forwarded_proto;", "X-Forwarded-Proto https;");
  if (!conf.includes("listen 7575 ssl;")) throw new Error("nginx template changed: TLS listen not applied");
}
mkdirSync("/tmp/nginx", { recursive: true });
writeFileSync("/tmp/nginx/nginx.conf", conf);

const children = [];
let stopping = false;
function stop(code) {
  if (stopping) return;
  stopping = true;
  for (const c of children) if (c.exitCode === null) c.kill("SIGTERM");
  setTimeout(() => process.exit(code), 5000).unref();
  Promise.all(children.map((c) => (c.exitCode === null ? new Promise((r) => c.once("exit", r)) : null))).then(() =>
    process.exit(code),
  );
}
function run(name, cmd, args, extra = {}) {
  const c = spawn(cmd, args, { stdio: "inherit", env: { ...env, ...extra } });
  c.on("exit", (code, sig) => {
    if (!stopping) console.error(`${name} exited (${sig ?? code}), stopping`);
    stop(code || 1);
  });
  children.push(c);
}
for (const s of ["SIGTERM", "SIGINT"]) process.on(s, () => stop(0));

run("nginx", "nginx", ["-p", "/tmp/nginx", "-c", "/tmp/nginx/nginx.conf", "-e", "stderr", "-g", "daemon off; pid /tmp/nginx/nginx.pid;"]);
if (env.REDIS_IS_EXTERNAL === "true") console.log(`Using external Redis server at redis://${env.REDIS_HOST}:${env.REDIS_PORT}`);
else run("valkey", "valkey-server", [`${app}/redis.conf`, "--protected-mode", "yes"]);
run("homarr", "node", [`${app}/apps/nextjs/server.js`], {
  HOSTNAME: "0.0.0.0",
  NODE_OPTIONS: `--max-semi-space-size=4 ${env.NODE_OPTIONS ?? ""}`,
});
