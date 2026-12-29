// Unit tests for the diff tokenizer. Run: node --test unit/   (Node 22.6+ strips the TypeScript types).
import test from "node:test";
import assert from "node:assert/strict";
import { detectLang, highlightHunk } from "../../web/src/syntax.ts";

const hunk = (lines) => ({ header: "@@", oldStart: 1, newStart: 1, lines });
const flat = (t) => t.filter(([c]) => c).map(([c, x]) => `${c}:${x}`);
const lex = (path, lines) => {
  const d = detectLang(path, lines.map((l) => l.slice(1)));
  return { d, toks: d ? highlightHunk(hunk(lines), d.id) : [] };
};

test("detects language from extension, file name and tsconfig", () => {
  assert.equal(detectLang("a/b/main.go", []).name, "Go");
  assert.equal(detectLang("web/src/app.tsx", []).name, "TypeScript");
  assert.equal(detectLang("Dockerfile", []).name, "Dockerfile");
  assert.equal(detectLang("build/Dockerfile.prod", []).name, "Dockerfile");
  assert.equal(detectLang("Makefile", []).name, "Makefile");
  assert.equal(detectLang("tsconfig.build.json", []).id, "jsonc");
  assert.equal(detectLang(".env.local", []).name, "Config");
  assert.equal(detectLang("notes.txt", []), null);
  assert.equal(detectLang("LICENSE", ["MIT License"]), null);
});

test("detects language from content when the name says nothing", () => {
  assert.equal(detectLang("run", ["#!/usr/bin/env python3", "print(1)"]).name, "Python");
  assert.equal(detectLang("run", ["#!/bin/sh", "ls"]).name, "Shell");
  assert.equal(detectLang("run", ["#!/usr/bin/env node"]).name, "JavaScript");
  assert.equal(detectLang("blob", ["{", '  "a": 1,', '  "b": 2', "}"]).name, "JSON");
  assert.equal(detectLang("blob", ["<?xml version='1.0'?>", "<a/>"]).name, "XML");
  assert.equal(detectLang("blob", ["a: 1", "b: 2", "c:", "  - x"]).name, "YAML");
  assert.equal(detectLang("blob", ["package main", "", "func main() {}"]).name, "Go");
});

test("keeps block comments and multi-line strings across lines of a stream", () => {
  const { toks } = lex("a.go", [" /* start", "+ still comment func", " */ func f() {}", "+x := `raw", "+still raw`"]);
  assert.deepEqual(flat(toks[1]), ["cm: still comment func"]);
  assert.ok(flat(toks[2]).includes("kw:func"));
  assert.deepEqual(flat(toks[4]), ["str:still raw`"]);
});

test("old side and new side are lexed separately", () => {
  // the removed line opens a comment that the added line does not
  const { toks } = lex("a.js", ["-/* old", "+let x = 1;", " let y = 2;"]);
  assert.ok(flat(toks[1]).includes("kw:let"), "added line is code");
  assert.ok(flat(toks[2]).includes("kw:let"), "context line follows the new side");
  assert.deepEqual(flat(toks[0]), ["cm:/* old"]);
});

test("missing-newline markers get no tokens", () => {
  const { toks } = lex("a.go", ["+var a = 1", "\\ No newline at end of file"]);
  assert.equal(toks[1], null);
});

test("language specifics", () => {
  assert.deepEqual(flat(lex("a.json", ['+{ "a": 1, "ok": true }']).toks[0]), ['prop:"a"', "num:1", 'prop:"ok"', "lit:true"]);
  assert.ok(flat(lex("a.ts", ["+const r = /ab+c/g, d = 4 / 2;"]).toks[0]).includes("str:/ab+c/g"));
  assert.ok(!flat(lex("a.ts", ["+const r = 4 / 2 / 1;"]).toks[0]).some((t) => t.startsWith("str")), "division is not a regex");
  assert.ok(flat(lex("x.c", ["+#include <stdio.h>"]).toks[0]).includes("str:<stdio.h>"));
  assert.ok(!flat(lex("x.c", ["+vector<int> v;"]).toks[0]).some((t) => t.startsWith("str")), "template brackets are not a header");
  assert.ok(flat(lex("lib.rs", ["+let c = 'x'; fn f<'a>() {}"]).toks[0]).includes("meta:'a"));
  assert.ok(flat(lex("s.sql", ["+select 1 from t -- note"]).toks[0]).includes("kw:from"), "SQL keywords ignore case");
  assert.ok(flat(lex("p.py", ['+x = """a', '+b"""']).toks[1]).includes('str:b"""'));
  assert.ok(flat(lex("a.yml", ["+- name: foo # c"]).toks[0]).includes("prop:name"));
  assert.ok(flat(lex("i.html", ['+<a href="x" data-y=z>t</a>']).toks[0]).includes("attr:href"));
  assert.ok(flat(lex("m.md", ["+## Title"]).toks[0]).includes("kw:## Title"));
});

test("a stray apostrophe or a very long line does not break coloring", () => {
  const { toks } = lex("a.yml", ["+text: it's fine # c"]);
  assert.ok(flat(toks[0]).includes("cm:# c"));
  assert.ok(flat(lex("a.sh", ["+echo hi # don't stop", "+if true; then :; fi"]).toks[1]).includes("kw:if"));
  const long = "+" + "a".repeat(5000);
  assert.deepEqual(lex("a.js", [long]).toks[0], [["", "a".repeat(5000)]]);
});
