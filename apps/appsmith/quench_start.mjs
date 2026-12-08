// Appsmith launcher, in place of upstream's entrypoint.sh and supervisord: renders the Caddyfile and
// index.html with upstream's caddy-reconfigure.mjs, then runs Caddy, RTS and the Java server. Needs
// APPSMITH_DB_URL (MongoDB-compatible) and APPSMITH_REDIS_URL. The encryption password and salt come
// from the environment, else from /appsmith-stacks (generated once): losing them makes every saved
// datasource credential unreadable. If any process exits, the others are stopped and so is this one.
import { spawn } from "node:child_process"
import { randomBytes } from "node:crypto"
import fs from "node:fs"

const env = process.env
const stacks = "/appsmith-stacks"
env.TMP ||= "/tmp/appsmith"
env.WWW_PATH ||= env.TMP + "/www"
env._APPSMITH_CADDY ||= "/usr/bin/caddy"
env.PORT ||= "8000"
// rate limiting needs the caddy-ratelimit plugin, which this image's plain Caddy build does not carry
env.APPSMITH_RATE_LIMIT ||= "disabled"
env.APPSMITH_DISABLE_IFRAME_WIDGET_SANDBOX ||= "true"
env.APPSMITH_GIT_ROOT ||= stacks + "/git-storage"
env.XDG_DATA_HOME ||= env.TMP + "/caddy"
env.XDG_CONFIG_HOME ||= env.TMP + "/caddy"
env.APPSMITH_DB_URL ||= env.APPSMITH_MONGODB_URI || ""

// The server writes admin settings (APPSMITH_ADMIN_EMAILS and the Admin Settings page) to this file and
// fails signup if it cannot lock it. Upstream's entrypoint loads it at start; the container env wins.
env.APPSMITH_ENVFILE_PATH ||= stacks + "/configuration/docker.env"
fs.mkdirSync(stacks + "/configuration", { recursive: true })
if (!fs.existsSync(env.APPSMITH_ENVFILE_PATH)) fs.writeFileSync(env.APPSMITH_ENVFILE_PATH, "", { mode: 0o600 })
for (const line of fs.readFileSync(env.APPSMITH_ENVFILE_PATH, "utf8").split("\n")) {
  const m = line.match(/^\s*([A-Za-z_][A-Za-z0-9_]*)=(.*)$/)
  if (m && !(m[1] in env)) env[m[1]] = m[2].replace(/^(['"])(.*)\1$/, "$2")
}

for (const k of ["APPSMITH_DB_URL", "APPSMITH_REDIS_URL"]) {
  if (!env[k]) {
    console.error(`quench: ${k} is required (Appsmith keeps its data in an external store)`)
    process.exit(1)
  }
}
if (!/^mongodb(\+srv)?:\/\//.test(env.APPSMITH_DB_URL)) {
  console.error("quench: APPSMITH_DB_URL must be a mongodb:// URL (the server build is MongoDB-only)")
  process.exit(1)
}

for (const [k, file] of [["APPSMITH_ENCRYPTION_PASSWORD", ".encryption-password"], ["APPSMITH_ENCRYPTION_SALT", ".encryption-salt"]]) {
  if (env[k]) continue
  const p = `${stacks}/${file}`
  if (!fs.existsSync(p)) fs.writeFileSync(p, randomBytes(24).toString("hex"), { mode: 0o600 })
  env[k] = fs.readFileSync(p, "utf8").trim()
}

fs.mkdirSync(env.WWW_PATH, { recursive: true })
fs.mkdirSync(env.APPSMITH_GIT_ROOT, { recursive: true })
fs.copyFileSync("/opt/appsmith/loading.html", env.WWW_PATH + "/loading.html")

const children = []
let stopping = false
const stopAll = (code) => {
  if (stopping) return
  stopping = true
  for (const c of children) c.kill("SIGTERM")
  setTimeout(() => process.exit(code), 10000).unref()
  Promise.all(children.map((c) => new Promise((r) => (c.exitCode !== null ? r() : c.on("exit", r))))).then(() => process.exit(code))
}
const run = (name, cmd, args, opts = {}) => {
  const c = spawn(cmd, args, { stdio: "inherit", env, ...opts })
  c.on("exit", (code, sig) => {
    if (!stopping) console.error(`quench: ${name} exited (${code ?? sig}), stopping`)
    stopAll(code || 1)
  })
  children.push(c)
  return c
}
for (const s of ["SIGTERM", "SIGINT"]) process.on(s, () => stopAll(0))

const ok = async (url) => {
  try {
    return (await fetch(url, { signal: AbortSignal.timeout(3000) })).ok
  } catch {
    return false
  }
}
const waitFor = async (url) => {
  while (!stopping && !(await ok(url))) await new Promise((r) => setTimeout(r, 1000))
}

// renders $TMP/Caddyfile plus index.html and 404.html into $WWW_PATH
await new Promise((res, rej) =>
  spawn("node", ["/opt/appsmith/caddy-reconfigure.mjs"], { stdio: "inherit", env, cwd: "/opt/appsmith" })
    .on("exit", (c) => (c === 0 ? res() : rej(new Error(`caddy-reconfigure.mjs exited ${c}`)))),
)
run("caddy", env._APPSMITH_CADDY, ["run", "--config", env.TMP + "/Caddyfile"])
run("rts", "node", ["--enable-source-maps", "/opt/appsmith/rts/bundle/server.js"])
await waitFor(`http://127.0.0.1:${env.APPSMITH_RTS_PORT || 8091}/rts-api/v1/health-check`)
run("backend", "java", [
  ...(env.APPSMITH_JAVA_ARGS || "").split(/\s+/).filter(Boolean),
  ...(env.APPSMITH_JAVA_HEAP_ARG || "").split(/\s+/).filter(Boolean),
  "--add-opens", "java.base/java.lang=ALL-UNNAMED",
  "--add-opens", "java.base/java.time=ALL-UNNAMED",
  "--add-opens", "java.base/java.nio=ALL-UNNAMED",
  "--add-opens", "java.base/java.util=ALL-UNNAMED",
  "-Dserver.port=8080",
  "-XX:+ShowCodeDetailsInExceptionMessages",
  "-Djava.io.tmpdir=" + env.TMP,
  "-Dlog4j2.formatMsgNoLookups=true",
  "-jar", "server.jar",
], { cwd: "/opt/appsmith/server/mongo" })
await waitFor("http://127.0.0.1:8080/api/v1/health")
fs.rmSync(env.WWW_PATH + "/loading.html", { force: true })
console.log("quench: Appsmith is up")
