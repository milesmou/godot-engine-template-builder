const { readFileSync, writeFileSync } = require("node:fs");
const { join } = require("node:path");
const { brotliCompressSync, constants } = require("node:zlib");

const stage = process.argv[2];
const glue = readFileSync(join(stage, "godot.js"), "utf8");
const requiredGlue = ["GodotJSWrapper", "copyToFS", "godot_js_wrapper_interface_get", "godot_js_wrapper_create_cb"];
const missingGlue = requiredGlue.filter(marker => !glue.includes(marker));
if (missingGlue.length > 0) {
  throw new Error(`Godot Engine or JavaScriptBridge wrapper missing: ${missingGlue.join(", ")}`);
}

const wasm = readFileSync(join(stage, "godot.wasm"));
const moduleImports = WebAssembly.Module.imports(new WebAssembly.Module(wasm));
const functions = new Set(moduleImports.filter(item => item.kind === "function").map(item => item.name));
for (const name of ["godot_js_wrapper_interface_get", "godot_js_wrapper_create_cb"]) {
  const entries = [...glue.matchAll(new RegExp(`(?:[{,])([A-Za-z0-9_$]+):_${name}(?=[,}])`, "g"))];
  if (entries.length !== 1 || !functions.has(entries[0][1])) {
    throw new Error(`JavaScriptBridge import missing: ${name}`);
  }
}

writeFileSync(join(stage, "godot.wasm.br"), brotliCompressSync(wasm, {
  params: { [constants.BROTLI_PARAM_QUALITY]: 11 },
}));
