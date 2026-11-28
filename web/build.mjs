// Builds the frontend into dist/, or with --tests the unit tests into .cache/.
import { build } from "esbuild";
import { cp, mkdir, readdir, rm } from "node:fs/promises";

const tests = process.argv.includes("--tests");

if (tests) {
  await rm(".cache/tests", { recursive: true, force: true });
  const files = (await readdir("test")).filter((f) => f.endsWith(".test.ts"));
  await build({
    entryPoints: files.map((f) => `test/${f}`),
    outdir: ".cache/tests",
    outExtension: { ".js": ".mjs" },
    bundle: true,
    platform: "node",
    format: "esm",
    sourcemap: "inline",
    logLevel: "warning",
  });
  // The cross-language CRDT test in Go drives this replica over stdio.
  await build({
    entryPoints: ["test/crdt-peer.ts"],
    outfile: ".cache/crdt-peer.mjs",
    bundle: true,
    platform: "node",
    format: "esm",
    logLevel: "warning",
  });
} else {
  await mkdir("dist", { recursive: true });
  await build({
    entryPoints: ["src/main.ts"],
    outfile: "dist/app.js",
    bundle: true,
    format: "iife",
    target: "es2022",
    minify: true,
    legalComments: "none",
    logLevel: "warning",
  });
  await cp("src/index.html", "dist/index.html");
  await cp("src/style.css", "dist/style.css");
}
