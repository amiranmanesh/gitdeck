// Small offline syntax highlighter for the diff view: language detection plus a tokenizer.
//
// No dependency and no network: a few hundred lines that know comments, strings, numbers,
// keywords and a handful of language specifics. A diff only shows pieces of a file, so each
// hunk is lexed as two streams (old side = context + removed, new side = context + added)
// with block comments and multi-line strings carried between lines of the same hunk.

import type { Hunk } from "./types";

/** One colored piece of a line. The class is "" for plain text, else one of the t-* names. */
export type Tok = [cls: string, text: string];

type Rule = [cls: string, re: RegExp, first?: string, leadOnly?: boolean, skipOnProp?: boolean];
interface StrDef {
  o: string;
  c: string;
  esc?: boolean;
  multi?: boolean;
}
interface Lang {
  name: string;
  kw?: string;
  lit?: string;
  ty?: string;
  ci?: boolean; // keywords are case-insensitive
  line?: string[]; // line comment starters
  cmWS?: boolean; // a line comment must follow whitespace or the line start
  block?: [string, string][];
  str?: StrDef[];
  rules?: Rule[];
  dash?: boolean; // identifiers may contain "-"
  caps?: boolean; // Capitalised words are types, ALL_CAPS words are constants
  calls?: boolean; // name( is a function call
  keys?: boolean; // "name": is a key
  words?: boolean; // false: leave words and numbers alone (markdown)
  rx?: boolean; // JavaScript regex literals
  markup?: boolean;
  pre?: (line: string) => number;
}

const set = (s?: string) => new Set(s ? s.split(" ") : []);

const Q: StrDef = { o: '"', c: '"', esc: true };
const S: StrDef = { o: "'", c: "'", esc: true };
const SL: StrDef = { o: "'", c: "'" };
const B: StrDef = { o: "`", c: "`", esc: true, multi: true };
const CBLK: [string, string][] = [["/*", "*/"]];
const SLASH = ["//"];
const HASH = ["#"];

const ANNOT: Rule = ["meta", /@[A-Za-z_][\w.]*/y, "@"];

const JS_KW = "break case catch class const continue debugger default delete do else enum export extends finally for function if implements import in instanceof interface let new package private protected public return static super switch this throw try typeof var void while with yield async await";
const JS_LIT = "true false null undefined NaN Infinity";

const LANGS: Record<string, Lang> = {
  js: { name: "JavaScript", kw: JS_KW, lit: JS_LIT, line: SLASH, block: CBLK, str: [Q, S, B], calls: true, caps: true, rx: true },
  ts: {
    name: "TypeScript",
    kw: JS_KW + " namespace declare abstract readonly keyof satisfies override infer",
    lit: JS_LIT,
    ty: "string number boolean any unknown never object symbol bigint",
    line: SLASH,
    block: CBLK,
    str: [Q, S, B],
    calls: true,
    caps: true,
    rx: true,
    rules: [ANNOT],
  },
  go: {
    name: "Go",
    kw: "break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var",
    lit: "true false nil iota",
    ty: "string int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 uintptr float32 float64 complex64 complex128 bool byte rune error any",
    line: SLASH,
    block: CBLK,
    str: [Q, { o: "`", c: "`", multi: true }],
    rules: [["str", /'(?:\\.[^']*|[^'\\])'/y, "'"]],
    calls: true,
    caps: true,
  },
  py: {
    name: "Python",
    kw: "and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case",
    lit: "True False None self cls",
    ty: "int str float bool list dict set tuple bytes object",
    line: HASH,
    str: [
      { o: '"""', c: '"""', esc: true, multi: true },
      { o: "'''", c: "'''", esc: true, multi: true },
      Q,
      S,
    ],
    rules: [["meta", /@[A-Za-z_][\w.]*/y, "@", true]],
    calls: true,
    caps: true,
  },
  rust: {
    name: "Rust",
    kw: "as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return static struct super trait type unsafe use where while",
    lit: "true false self Self None Some Ok Err",
    ty: "i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize f32 f64 bool char str String Vec Option Result Box",
    line: SLASH,
    block: CBLK,
    str: [{ o: '"', c: '"', esc: true, multi: true }],
    rules: [
      ["str", /b?'(?:\\.[^']*|[^'\\])'/y, "b'"],
      ["meta", /#!?\[[^\]]*\]/y, "#"],
      ["fn", /[A-Za-z_]\w*!(?=[(\[{])/y],
      ["meta", /'[A-Za-z_]\w*/y, "'"],
    ],
    calls: true,
    caps: true,
  },
  java: {
    name: "Java",
    kw: "abstract assert break case catch class const continue default do else enum extends final finally for goto if implements import instanceof interface native new package private protected public return static strictfp super switch synchronized this throw throws transient try volatile while var record sealed permits yield",
    lit: "true false null",
    ty: "int long short byte char float double boolean void String Object",
    line: SLASH,
    block: CBLK,
    str: [{ o: '"""', c: '"""', esc: true, multi: true }, Q, S],
    rules: [ANNOT],
    calls: true,
    caps: true,
  },
  kotlin: {
    name: "Kotlin",
    kw: "as break class continue do else for fun if in interface is object package return super this throw try typealias val var when while by catch constructor finally import init abstract companion const data enum final inner internal lateinit open operator override private protected public sealed suspend vararg",
    lit: "true false null",
    ty: "Int Long Short Byte Char Float Double Boolean String Unit Any Nothing",
    line: SLASH,
    block: CBLK,
    str: [{ o: '"""', c: '"""', multi: true }, Q, S],
    rules: [ANNOT],
    calls: true,
    caps: true,
  },
  swift: {
    name: "Swift",
    kw: "actor as associatedtype async await break case catch class continue default defer deinit do else enum extension fallthrough fileprivate final for func guard if import in indirect init inout internal is lazy let mutating nonmutating open operator override private protocol public repeat required rethrows return static struct subscript super switch throw throws try typealias var weak where while willSet didSet",
    lit: "true false nil self Self",
    ty: "Int Double Float Bool String Character Array Dictionary Set Optional Any",
    line: SLASH,
    block: CBLK,
    str: [{ o: '"""', c: '"""', esc: true, multi: true }, Q],
    rules: [["meta", /[@#][A-Za-z_]\w*/y, "@#"]],
    calls: true,
    caps: true,
  },
  c: {
    name: "C / C++",
    kw: "auto break case catch class const constexpr continue default delete do else enum explicit extern for friend goto if inline namespace new noexcept operator private protected public register return sizeof static struct switch template this throw try typedef typename union using virtual volatile while override final",
    lit: "true false NULL nullptr",
    ty: "int long short char float double void bool unsigned signed size_t ssize_t uint8_t uint16_t uint32_t uint64_t int8_t int16_t int32_t int64_t string wchar_t",
    line: SLASH,
    block: CBLK,
    str: [Q, S],
    rules: [
      ["str", /(?<=^\s*#\s*include\s*)<[^>\n]+>/y, "<"],
      ["meta", /#[ \t]*[A-Za-z_]\w*/y, "#", true],
    ],
    calls: true,
  },
  cs: {
    name: "C#",
    kw: "abstract as base break case catch checked class const continue default delegate do else enum event explicit extern finally fixed for foreach goto if implicit in interface internal is lock namespace new operator out override params private protected public readonly ref return sealed sizeof stackalloc static struct switch this throw try typeof unchecked unsafe using virtual volatile while var async await record init required get set yield partial where",
    lit: "true false null",
    ty: "bool byte char decimal double float int long object sbyte short string uint ulong ushort void dynamic",
    line: SLASH,
    block: CBLK,
    str: [{ o: '@"', c: '"', multi: true }, { o: '"""', c: '"""', multi: true }, Q, S],
    rules: [["meta", /#[ \t]*[a-z]+/y, "#", true]],
    calls: true,
    caps: true,
  },
  php: {
    name: "PHP",
    kw: "abstract and array as break callable case catch class clone const continue declare default do echo else elseif empty extends final finally fn for foreach function global goto if implements include include_once instanceof insteadof interface isset list match namespace new or print private protected public readonly require require_once return static switch throw trait try unset use var while xor yield",
    lit: "true false null TRUE FALSE NULL",
    line: ["//", "#"],
    block: CBLK,
    str: [{ ...Q, multi: true }, { ...S, multi: true }],
    rules: [
      ["meta", /<\?php|<\?=|\?>/y, "<?"],
      ["var", /\$[A-Za-z_]\w*/y, "$"],
    ],
    calls: true,
    caps: true,
  },
  ruby: {
    name: "Ruby",
    kw: "alias and begin break case class def defined? do else elsif end ensure for if in module next not or redo rescue retry return super then undef unless until when while yield lambda proc require require_relative include extend attr_accessor attr_reader attr_writer puts raise private public protected",
    lit: "true false nil self",
    line: HASH,
    str: [{ ...Q, multi: true }, { ...S, multi: true }],
    rules: [
      ["var", /@@?[A-Za-z_]\w*/y, "@"],
      ["lit", /(?<![:\w]):[A-Za-z_]\w*[?!]?/y, ":"],
    ],
    calls: true,
    caps: true,
  },
  sh: {
    name: "Shell",
    kw: "if then else elif fi for while until do done case esac in function select time return exit break continue local export readonly declare unset source alias set shift trap eval exec",
    lit: "true false",
    ty: "echo printf cd pwd read test",
    line: HASH,
    cmWS: true,
    str: [{ ...Q, multi: true }, { ...SL, multi: true }],
    rules: [
      ["var", /\$(?:\{[^}]*\}|\([^)]*\)|[A-Za-z_]\w*|[0-9@#?$!*-])/y, "$"],
      ["attr", /(?<=\s)--?[A-Za-z][\w-]*/y, "-"],
    ],
  },
  sql: {
    name: "SQL",
    ci: true,
    kw: "select from where and or not insert into values update set delete create table alter drop index view primary key foreign references constraint default join inner left right outer full cross on group by order having limit offset union all distinct as case when then else end in is like ilike between exists asc desc begin commit rollback transaction with returning unique check cascade add column to rename function trigger procedure declare for each row execute grant revoke using over partition if replace",
    lit: "true false null",
    ty: "int integer bigint smallint serial bigserial text varchar char boolean bool date time timestamp timestamptz numeric decimal float double real json jsonb uuid bytea",
    line: ["--"],
    block: CBLK,
    str: [{ o: "'", c: "'", esc: true }, { o: '"', c: '"' }, { o: "`", c: "`" }],
    calls: true,
  },
  html: { name: "HTML", markup: true },
  xml: { name: "XML", markup: true },
  css: {
    name: "CSS",
    kw: "important",
    block: CBLK,
    str: [Q, S],
    dash: true,
    calls: true,
    pre: (l) => (/^\s*[\w-]+\s*:/.test(l) && !l.includes("{") ? 1 : 0),
    rules: [
      ["kw", /@[\w-]+/y, "@"],
      ["var", /--[\w-]+/y, "-"],
      ["num", /#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})(?![\w-])/y, "#"],
      ["ty", /[.#][A-Za-z_-][\w-]*/y, ".#", false, true],
      ["fn", /::?[a-z-]+/y, ":", false, true],
    ],
  },
  scss: {
    name: "SCSS",
    kw: "important",
    line: SLASH,
    block: CBLK,
    str: [Q, S],
    dash: true,
    calls: true,
    pre: (l) => (/^\s*[\w-]+\s*:/.test(l) && !l.includes("{") ? 1 : 0),
    rules: [
      ["kw", /@[\w-]+/y, "@"],
      ["var", /\$[\w-]+|--[\w-]+/y, "$-"],
      ["num", /#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})(?![\w-])/y, "#"],
      ["ty", /[.#%][A-Za-z_-][\w-]*/y, ".#%", false, true],
      ["fn", /::?[a-z-]+/y, ":", false, true],
    ],
  },
  json: { name: "JSON", lit: "true false null", str: [Q], keys: true },
  jsonc: { name: "JSON", lit: "true false null", line: SLASH, block: CBLK, str: [Q], keys: true },
  yaml: {
    name: "YAML",
    lit: "true false null yes no on off True False Null ~",
    line: HASH,
    cmWS: true,
    str: [Q, SL],
    dash: true,
    keys: true,
    rules: [
      ["prop", /[^\s#:'"{}[\],&*!|>%@`-][^:#]*?(?=\s*:(?:\s|$))/y, undefined, true],
      ["var", /[&*][\w-]+/y, "&*"],
      ["meta", /!!?[\w-]*/y, "!"],
      ["meta", /---|\.\.\./y, "-.", true],
    ],
  },
  toml: {
    name: "TOML",
    lit: "true false",
    line: HASH,
    str: [{ o: '"""', c: '"""', esc: true, multi: true }, { o: "'''", c: "'''", multi: true }, Q, SL],
    dash: true,
    rules: [
      ["meta", /\[\[?[^\]\n]+\]\]?/y, "[", true],
      ["prop", /[A-Za-z0-9_.-]+(?=\s*=)/y, undefined, true],
    ],
  },
  conf: {
    name: "Config",
    lit: "true false",
    line: ["#", ";"],
    cmWS: true,
    str: [Q, SL],
    dash: true,
    rules: [
      ["meta", /\[[^\]\n]+\]/y, "[", true],
      ["prop", /[A-Za-z0-9_.-]+(?=\s*[=:])/y, undefined, true],
    ],
  },
  md: {
    name: "Markdown",
    words: false,
    block: [["<!--", "-->"]],
    rules: [
      ["kw", /#{1,6}[ \t].*/y, "#", true],
      ["meta", /(?:```|~~~).*/y, "`~", true],
      ["kw", /(?:[-*+]|\d+\.)(?=\s)/y, "-*+0123456789", true],
      ["meta", />/y, ">", true],
      ["str", /`[^`\n]+`/y, "`"],
      ["fn", /\[[^\]\n]*\]\([^)\n]*\)/y, "["],
    ],
  },
  lua: {
    name: "Lua",
    kw: "and break do else elseif end for function goto if in local not or repeat return then until while",
    lit: "true false nil",
    line: ["--"],
    block: [["--[[", "]]"]],
    str: [Q, S, { o: "[[", c: "]]", multi: true }],
    calls: true,
  },
  dart: {
    name: "Dart",
    kw: "abstract as assert async await break case catch class const continue covariant default deferred do dynamic else enum export extends extension external factory final finally for Function get hide if implements import in interface is late library mixin new on operator part required rethrow return set show static super switch sync this throw try typedef var void while with yield",
    lit: "true false null",
    line: SLASH,
    block: CBLK,
    str: [{ o: "'''", c: "'''", esc: true, multi: true }, { o: '"""', c: '"""', esc: true, multi: true }, Q, S],
    rules: [ANNOT],
    calls: true,
    caps: true,
  },
  proto: {
    name: "Protobuf",
    kw: "syntax package import option message enum service rpc returns repeated optional required oneof map reserved extend stream",
    lit: "true false",
    ty: "double float int32 int64 uint32 uint64 sint32 sint64 fixed32 fixed64 sfixed32 sfixed64 bool string bytes",
    line: SLASH,
    block: CBLK,
    str: [Q, S],
    caps: true,
  },
  graphql: {
    name: "GraphQL",
    kw: "query mutation subscription fragment on type interface union enum input scalar schema extend directive implements",
    lit: "true false null",
    ty: "Int Float String Boolean ID",
    line: HASH,
    str: [{ o: '"""', c: '"""', multi: true }, Q],
    rules: [
      ["var", /\$\w+/y, "$"],
      ["meta", /@\w+/y, "@"],
    ],
    caps: true,
  },
  hcl: {
    name: "Terraform",
    kw: "resource variable output module provider data locals terraform for in if",
    lit: "true false null",
    line: ["#", "//"],
    block: CBLK,
    str: [Q],
    dash: true,
    calls: true,
    rules: [["prop", /[\w-]+(?=\s*=(?!=))/y, undefined, true]],
  },
  docker: {
    name: "Dockerfile",
    line: HASH,
    cmWS: true,
    str: [Q, SL],
    rules: [
      ["kw", /(?:FROM|RUN|CMD|LABEL|MAINTAINER|EXPOSE|ENV|ADD|COPY|ENTRYPOINT|VOLUME|USER|WORKDIR|ARG|ONBUILD|STOPSIGNAL|HEALTHCHECK|SHELL|AS)\b/iy, undefined, true],
      ["var", /\$(?:\{[^}]*\}|[A-Za-z_]\w*)/y, "$"],
      ["attr", /(?<=\s)--[\w-]+/y, "-"],
    ],
  },
  make: {
    name: "Makefile",
    kw: "ifeq ifneq ifdef ifndef else endif include define endef export override",
    line: HASH,
    str: [Q, SL],
    rules: [
      ["var", /\$(?:\([^)]*\)|\{[^}]*\}|[@<^?*%])/y, "$"],
      ["fn", /[\w./%$()-]+(?=\s*:(?![=]))/y, undefined, true],
      ["prop", /\w+(?=\s*[:+?]?=)/y, undefined, true],
    ],
  },
};

// ---- detection ------------------------------------------------------------------------

const EXT: Record<string, string> = {
  go: "go", mod: "go",
  js: "js", jsx: "js", mjs: "js", cjs: "js",
  ts: "ts", tsx: "ts", mts: "ts", cts: "ts",
  json: "json", webmanifest: "json", jsonc: "jsonc", json5: "jsonc",
  py: "py", pyw: "py", pyi: "py",
  rs: "rust",
  java: "java",
  kt: "kotlin", kts: "kotlin",
  swift: "swift",
  c: "c", h: "c", cpp: "c", cc: "c", cxx: "c", hpp: "c", hh: "c", hxx: "c", ino: "c", m: "c", mm: "c",
  cs: "cs",
  php: "php", phtml: "php",
  rb: "ruby", rake: "ruby", gemspec: "ruby", ru: "ruby",
  sh: "sh", bash: "sh", zsh: "sh", ksh: "sh",
  sql: "sql",
  html: "html", htm: "html", xhtml: "html", vue: "html", svelte: "html",
  xml: "xml", svg: "xml", plist: "xml", xsd: "xml", xsl: "xml", xslt: "xml", csproj: "xml", props: "xml", targets: "xml", storyboard: "xml", xib: "xml",
  css: "css", scss: "scss", less: "scss",
  yml: "yaml", yaml: "yaml",
  toml: "toml",
  ini: "conf", cfg: "conf", conf: "conf", properties: "conf", env: "conf", editorconfig: "conf",
  md: "md", markdown: "md", mdx: "md",
  lua: "lua",
  dart: "dart",
  proto: "proto",
  graphql: "graphql", gql: "graphql",
  tf: "hcl", tfvars: "hcl", hcl: "hcl",
  dockerfile: "docker",
  mk: "make",
};

const NAMES: Record<string, string> = {
  dockerfile: "docker", containerfile: "docker",
  makefile: "make", gnumakefile: "make",
  rakefile: "ruby", gemfile: "ruby", podfile: "ruby", vagrantfile: "ruby", brewfile: "ruby",
  ".bashrc": "sh", ".zshrc": "sh", ".bash_profile": "sh", ".zprofile": "sh", ".profile": "sh",
  ".gitignore": "conf", ".dockerignore": "conf", ".npmignore": "conf", ".gitattributes": "conf", ".gitmodules": "conf", ".editorconfig": "conf", codeowners: "conf",
  ".babelrc": "jsonc", ".eslintrc": "jsonc", ".prettierrc": "jsonc",
  "go.mod": "go",
};

const SHEBANG: [RegExp, string][] = [
  [/\b(?:ba|z|k|da)?sh\b/, "sh"],
  [/\bpython[\d.]*\b/, "py"],
  [/\bnode\b|\bbun\b|\bdeno\b/, "js"],
  [/\bruby\b/, "ruby"],
  [/\bphp\b/, "php"],
  [/\blua\b/, "lua"],
];

function sniff(lines: string[]): string | null {
  const first = lines.find((l) => l.trim() !== "") ?? "";
  if (first.startsWith("#!")) {
    for (const [re, id] of SHEBANG) if (re.test(first)) return id;
  }
  if (/^<\?php/.test(first)) return "php";
  if (/^<\?xml|^<!DOCTYPE html|^<html[\s>]/i.test(first)) return /html/i.test(first) ? "html" : "xml";
  const body = lines.filter((l) => l.trim() !== "").slice(0, 60);
  if (body.length === 0) return null;
  const count = (re: RegExp) => body.filter((l) => re.test(l)).length;
  if (/^\s*[{[]/.test(first) && count(/^\s*"[^"]+"\s*:/) >= Math.max(2, body.length / 4)) return "json";
  if (count(/^package \w+\s*$/) > 0 && count(/^\s*func\b|^import\b/) > 0) return "go";
  if (count(/^\s*(?:def \w+\(.*\):|class \w+.*:|import \w+|from [\w.]+ import)/) >= 2) return "py";
  if (count(/^\s*(?:select|insert into|update|delete from|create table|alter table)\b/i) >= 1 && count(/;\s*$/) >= 1) return "sql";
  if (count(/^\s*(?:-\s+)?[\w.-]+:(?:\s|$)/) >= Math.max(3, body.length * 0.6)) return "yaml";
  return null;
}

export interface Detected {
  id: string;
  name: string;
}

/** Language id for a path and a sample of its lines (first lines of the shown hunks). */
export function detectLang(path: string, sample: string[]): Detected | null {
  const base = (path.split("/").pop() ?? path).toLowerCase();
  let id = NAMES[base];
  if (!id && base.startsWith("tsconfig") && base.endsWith(".json")) id = "jsonc";
  if (!id && base.startsWith("jsconfig") && base.endsWith(".json")) id = "jsonc";
  if (!id && (base.startsWith("dockerfile.") || base.endsWith(".dockerfile"))) id = "docker";
  if (!id && base.startsWith(".env")) id = "conf";
  if (!id) {
    const dot = base.lastIndexOf(".");
    if (dot >= 0) id = EXT[base.slice(dot + 1)];
  }
  if (!id) id = sniff(sample) ?? "";
  const L = LANGS[id];
  return L ? { id, name: L.name } : null;
}

// ---- tokenizer ------------------------------------------------------------------------

interface St {
  b: number; // inside block comment k-1
  s: number; // inside multi-line string k-1
  t: number; // markup: inside a tag
  p: number; // per-line scratch for lang.pre
}

interface Compiled extends Lang {
  kwS: Set<string>;
  litS: Set<string>;
  tyS: Set<string>;
  idRe: RegExp;
}

const compiled = new Map<string, Compiled>();
function compile(id: string): Compiled | null {
  const hit = compiled.get(id);
  if (hit) return hit;
  const L = LANGS[id];
  if (!L) return null;
  const lc = (s?: string) => (L.ci ? s?.toLowerCase() : s);
  const c: Compiled = {
    ...L,
    kwS: set(lc(L.kw)),
    litS: set(lc(L.lit)),
    tyS: set(lc(L.ty)),
    idRe: L.dash ? /[A-Za-z_\u00a1-\uffff][\w\u00a1-\uffff-]*/y : /[A-Za-z_$\u00a1-\uffff][\w$\u00a1-\uffff]*/y,
  };
  compiled.set(id, c);
  return c;
}

const NUM = /(?:0[xX][0-9a-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|(?:\d[\d_]*\.?[\d_]*|\.\d[\d_]*)(?:[eE][+-]?\d+)?)[A-Za-z%]*/y;
const RX = /\/(?:\\.|\[(?:\\.|[^\]\\])*\]|[^/\\\n[])+\/[dgimsuvy]*/y;
const MAX_LINE = 1500;

function scanStr(line: string, from: number, d: StrDef): { end: number; closed: boolean } {
  let j = from;
  const n = line.length;
  while (j < n) {
    if (d.esc && line[j] === "\\") {
      j += 2;
      continue;
    }
    if (line.startsWith(d.c, j)) return { end: j + d.c.length, closed: true };
    j++;
  }
  return { end: n, closed: false };
}

function lexLine(line: string, L: Compiled, st: St): Tok[] {
  const n = line.length;
  if (n > MAX_LINE) return [["", line]];
  const out: Tok[] = [];
  const push = (c: string, t: string) => {
    if (!t) return;
    const last = out[out.length - 1];
    if (last && last[0] === c) last[1] += t;
    else out.push([c, t]);
  };
  if (L.markup) return lexMarkup(line, st, push, out);
  if (L.pre) st.p = L.pre(line);
  let lead = -1; // length of the leading whitespace/dash run, computed on first use
  const blocks = L.block ?? [];
  const strs = L.str ?? [];
  const rules = L.rules ?? [];
  let i = 0;
  outer: while (i < n) {
    if (st.b) {
      const close = blocks[st.b - 1][1];
      const j = line.indexOf(close, i);
      if (j < 0) {
        push("cm", line.slice(i));
        i = n;
      } else {
        push("cm", line.slice(i, j + close.length));
        i = j + close.length;
        st.b = 0;
      }
      continue;
    }
    if (st.s) {
      const r = scanStr(line, i, strs[st.s - 1]);
      push("str", line.slice(i, r.end));
      i = r.end;
      if (r.closed) st.s = 0;
      continue;
    }
    const ch = line[i];
    if (ch === " " || ch === "\t") {
      let j = i + 1;
      while (j < n && (line[j] === " " || line[j] === "\t")) j++;
      push("", line.slice(i, j));
      i = j;
      continue;
    }
    for (let k = 0; k < blocks.length; k++) {
      const open = blocks[k][0];
      if (line.startsWith(open, i)) {
        st.b = k + 1;
        push("cm", open);
        i += open.length;
        continue outer;
      }
    }
    if (L.line) {
      for (const lc of L.line) {
        if (line.startsWith(lc, i) && (!L.cmWS || i === 0 || /\s/.test(line[i - 1]))) {
          push("cm", line.slice(i));
          i = n;
          continue outer;
        }
      }
    }
    for (const [cls, re, first, leadOnly, skipOnProp] of rules) {
      if (first && !first.includes(ch)) continue;
      if (skipOnProp && st.p) continue;
      if (leadOnly) {
        if (lead < 0) lead = /^[\s-]*/.exec(line)![0].length;
        if (i > lead) continue;
      }
      re.lastIndex = i;
      const m = re.exec(line);
      if (m && m[0].length > 0) {
        push(cls, m[0]);
        i += m[0].length;
        continue outer;
      }
    }
    if (L.rx && ch === "/") {
      const prev = line.slice(0, i).trimEnd().slice(-1);
      if (prev === "" || "(,=:[!&|?{};".includes(prev)) {
        RX.lastIndex = i;
        const m = RX.exec(line);
        if (m) {
          push("str", m[0]);
          i += m[0].length;
          continue;
        }
      }
    }
    for (let k = 0; k < strs.length; k++) {
      const d = strs[k];
      if (!line.startsWith(d.o, i)) continue;
      const r = scanStr(line, i + d.o.length, d);
      if (r.closed || d.multi) {
        push("str", line.slice(i, r.end));
        i = r.end;
        if (!r.closed) st.s = k + 1;
        continue outer;
      }
    }
    if (L.words === false) {
      push("", ch);
      i++;
      continue;
    }
    const code = ch.charCodeAt(0);
    if ((code >= 48 && code <= 57) || (ch === "." && /\d/.test(line[i + 1] ?? ""))) {
      NUM.lastIndex = i;
      const m = NUM.exec(line);
      if (m && m[0].length > 0) {
        push("num", m[0]);
        i += m[0].length;
        continue;
      }
    }
    L.idRe.lastIndex = i;
    const m = L.idRe.exec(line);
    if (m && m[0].length > 0) {
      const w = m[0];
      const key = L.ci ? w.toLowerCase() : w;
      const after = i + w.length;
      let cls = "";
      if (L.kwS.has(key)) cls = "kw";
      else if (L.litS.has(key)) cls = "lit";
      else if (L.tyS.has(key)) cls = "ty";
      else if (L.calls && line[after] === "(") cls = "fn";
      else if (L.pre && st.p && /^\s*:/.test(line.slice(after)) && i <= (lead < 0 ? (lead = /^[\s-]*/.exec(line)![0].length) : lead)) cls = "prop";
      else if (L.caps) {
        if (/^[A-Z][A-Z0-9_]+$/.test(w)) cls = "lit";
        else if (/^[A-Z]/.test(w)) cls = "ty";
      }
      push(cls, w);
      i = after;
      continue;
    }
    push("", ch);
    i++;
  }
  // JSON-style keys: a string directly followed by ":" is a key.
  if (L.keys) {
    for (let k = 0; k < out.length; k++) {
      if (out[k][0] === "str" && /^\s*:/.test(out[k + 1]?.[1] ?? "")) out[k][0] = "prop";
    }
  }
  return out;
}

function lexMarkup(line: string, st: St, push: (c: string, t: string) => void, out: Tok[]): Tok[] {
  const n = line.length;
  let i = 0;
  while (i < n) {
    if (st.b) {
      const j = line.indexOf("-->", i);
      if (j < 0) {
        push("cm", line.slice(i));
        i = n;
      } else {
        push("cm", line.slice(i, j + 3));
        i = j + 3;
        st.b = 0;
      }
      continue;
    }
    if (st.t) {
      const ws = /^\s+/.exec(line.slice(i));
      if (ws) {
        push("", ws[0]);
        i += ws[0].length;
        continue;
      }
      if (line.startsWith("/>", i) || line[i] === ">") {
        const l = line.startsWith("/>", i) ? 2 : 1;
        push("", line.slice(i, i + l));
        i += l;
        st.t = 0;
        continue;
      }
      if (line[i] === '"' || line[i] === "'") {
        const q = line[i];
        let j = line.indexOf(q, i + 1);
        j = j < 0 ? n : j + 1;
        push("str", line.slice(i, j));
        i = j;
        continue;
      }
      if (line[i] === "=") {
        push("", "=");
        i++;
        continue;
      }
      const m = /^[^\s=/>"']+/.exec(line.slice(i));
      if (m) {
        // unquoted value right after "="
        push(out.length > 0 && out[out.length - 1][1].endsWith("=") ? "str" : "attr", m[0]);
        i += m[0].length;
      } else {
        push("", line[i]);
        i++;
      }
      continue;
    }
    if (line.startsWith("<!--", i)) {
      st.b = 1;
      push("cm", "<!--");
      i += 4;
      continue;
    }
    const doc = /^<[!?][^>]*>?/.exec(line.slice(i));
    if (doc) {
      push("meta", doc[0]);
      i += doc[0].length;
      continue;
    }
    const tag = /^<\/?[A-Za-z][\w:.-]*/.exec(line.slice(i));
    if (tag) {
      push("", tag[0][1] === "/" ? "</" : "<");
      push("tag", tag[0].replace(/^<\/?/, ""));
      i += tag[0].length;
      st.t = 1;
      continue;
    }
    const ent = /^&#?\w+;/.exec(line.slice(i));
    if (ent) {
      push("num", ent[0]);
      i += ent[0].length;
      continue;
    }
    const j = line.slice(i + 1).search(/[<&]/);
    const end = j < 0 ? n : i + 1 + j;
    push("", line.slice(i, end));
    i = end;
  }
  return out;
}

/** Lex consecutive lines of one stream, carrying block comments and multi-line strings. */
function lexStream(lines: string[], L: Compiled): Tok[][] {
  const st: St = { b: 0, s: 0, t: 0, p: 0 };
  return lines.map((l) => lexLine(l, L, st));
}

/**
 * Colors for every line of a hunk, aligned with `h.lines`. Context and added lines come from
 * the new side, removed lines from the old side; "\ No newline" markers get null.
 */
export function highlightHunk(h: Hunk, langId: string, max = h.lines.length): (Tok[] | null)[] {
  const L = compile(langId);
  const res: (Tok[] | null)[] = new Array(Math.min(max, h.lines.length)).fill(null);
  if (!L) return res;
  const oldIdx: number[] = [];
  const newIdx: number[] = [];
  for (let i = 0; i < res.length; i++) {
    const m = h.lines[i][0];
    if (m === "\\") continue;
    if (m !== "+") oldIdx.push(i);
    if (m !== "-") newIdx.push(i);
  }
  const text = (i: number) => h.lines[i].slice(1);
  const oldT = lexStream(oldIdx.map(text), L);
  const newT = lexStream(newIdx.map(text), L);
  oldIdx.forEach((li, k) => {
    if (h.lines[li][0] === "-") res[li] = oldT[k];
  });
  newIdx.forEach((li, k) => {
    res[li] = newT[k];
  });
  return res;
}
