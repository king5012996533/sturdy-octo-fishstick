import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";

const root = join(import.meta.dir, "..");
const testFilePattern = /\.test\.[cm]?[jt]sx?$/;
const browserGlobalName = /\b(?:window|document|navigator)\b/;

function collectTestFiles(directory) {
    return readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
        const path = join(directory, entry.name);
        if (entry.isDirectory()) return collectTestFiles(path);
        return testFilePattern.test(entry.name) ? [relative(root, path)] : [];
    });
}

function run(files, extraArgs = []) {
    if (files.length === 0) return;
    const result = Bun.spawnSync([process.execPath, "test", ...extraArgs, ...files], {
        cwd: root,
        stdin: "inherit",
        stdout: "inherit",
        stderr: "inherit",
    });
    if (result.exitCode !== 0) process.exit(result.exitCode ?? 1);
}

const files = [...collectTestFiles(join(root, "test")), ...collectTestFiles(join(root, "src"))].sort();
const playwrightImport = /from\s+["']playwright[\"']/;
const isolated = files.filter((file) => {
    const source = readFileSync(join(root, file), "utf8");
    if (playwrightImport.test(source)) return true;
    return source.includes("globalThis") && browserGlobalName.test(source);
});
const shared = files.filter((file) => !isolated.includes(file));

run(shared);
// 浏览器用例要拉起真实 Chrome 并整页导航，5s 默认超时在 CI 上不稳定。
for (const file of isolated) run([file], ["--timeout", "30000"]);
