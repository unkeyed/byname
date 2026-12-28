// Local shortcut for embedding the same UI across backend rebuilds.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";

const stamp = "node_modules/.byname-build";
const env = Object.keys(process.env).filter(k => k === "NODE_ENV" || k.startsWith("VITE_")).sort();

function digest(root) {
  const hash = createHash("sha256");
  hash.update(JSON.stringify([process.version, process.platform, process.arch, env.map(k => [k, process.env[k]])]));
  function visit(dir) {
    for (const file of readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      if (dir === "." && ["node_modules", "dist"].includes(file.name)) continue;
      const path = dir + "/" + file.name;
      if (file.isDirectory()) visit(path);
      else {
        const data = readFileSync(path);
        hash.update(JSON.stringify([path, data.length]));
        hash.update(data);
      }
    }
  }
  visit(root);
  return hash.digest("hex");
}

const inputs = digest(".");
if (existsSync(stamp) && existsSync("dist/index.html") && readFileSync(stamp, "utf8") === inputs + digest("dist")) {
  console.log("Reusing unchanged web/dist");
} else {
  execFileSync("make", ["web"], { cwd: "..", stdio: "inherit" });
  if (digest(".") === inputs) writeFileSync(stamp, inputs + digest("dist"));
}
