export interface Summary {
  branch: string;
  detached: boolean;
  unborn: boolean;
  upstream?: string;
  ahead: number;
  behind: number;
  staged: number;
  unstaged: number;
  untracked: number;
  conflicted: number;
  state?: string;
  dirty: boolean;
  error?: string;
  updated: number;
}

export interface RepoView {
  id: string;
  name: string;
  path: string;
  rel: string;
  ws: string;
  summary: Summary;
}

export interface Workspace {
  id: string;
  path: string;
  missing?: boolean;
}

export type LabelColor = "red" | "orange" | "yellow" | "green" | "teal" | "blue" | "purple" | "pink" | "gray";

export interface RepoPref {
  hidden?: boolean;
  label?: string;
  color?: LabelColor;
}

/** Sidebar choices saved by the daemon: keyed by repo id / workspace id, never by path. */
export interface Layout {
  repos?: Record<string, RepoPref>;
  order?: Record<string, string[]>;
  collapsed?: Record<string, boolean>;
}

export interface StateResp {
  version: string;
  workspaces: Workspace[];
  repos: RepoView[];
  scanning: boolean;
  layout?: Layout;
  labelColors?: LabelColor[];
}

export interface Entry {
  path: string;
  orig?: string;
  x: string;
  y: string;
}

export interface Status {
  branch: string;
  oid: string;
  upstream?: string;
  detached: boolean;
  unborn: boolean;
  ahead: number;
  behind: number;
  staged: Entry[];
  unstaged: Entry[];
  untracked: Entry[];
  conflicted: Entry[];
  state: string;
  untrackedTruncated?: boolean;
}

export interface Label {
  name: string;
  kind: "branch" | "remote" | "tag" | "head";
  current?: boolean;
}

export interface Seg {
  c: number;
  k: number;
  d?: boolean;
}

export interface Row {
  hash: string;
  parents: string[];
  author: string;
  time: number;
  subject: string;
  refs?: Label[];
  wip?: boolean;
  col: number;
  color: number;
  width: number;
  in?: Seg[];
  thru?: Seg[];
  out?: Seg[];
}

export interface GraphPage {
  rows: Row[];
  offset: number;
  total: number;
  hasMore: boolean;
  key: string;
  wip: boolean;
}

export interface Hunk {
  header: string;
  oldStart: number;
  newStart: number;
  lines: string[];
}

export interface FileDiff {
  path: string;
  oldPath?: string;
  binary?: boolean;
  hunks: Hunk[];
  raw?: string;
  truncated?: boolean;
}

export interface CommitFile {
  path: string;
  oldPath?: string;
  status: string;
  add: number;
  del: number;
  binary?: boolean;
}

export interface CommitInfo {
  hash: string;
  parents: string[];
  author: string;
  email: string;
  time: number;
  committer: string;
  commitTime: number;
  message: string;
  files: CommitFile[];
}

export interface Branch {
  name: string;
  hash: string;
  upstream?: string;
  ahead: number;
  behind: number;
  gone?: boolean;
  current?: boolean;
  time: number;
  subject: string;
}

export interface Tag {
  name: string;
  hash: string;
  annotated?: boolean;
  time: number;
}

export interface Stash {
  index: number;
  hash: string;
  message: string;
  time: number;
}

export interface Refs {
  head: string;
  detached: boolean;
  branches: Branch[];
  remotes: Branch[];
  tags: Tag[];
  stashes: Stash[];
  remoteNames: string[];
}

export interface FsEntry {
  name: string;
  path: string;
  isRepo: boolean;
}

export interface FsResp {
  path: string;
  parent: string;
  home: string;
  entries: FsEntry[];
  isRepo: boolean;
}

export interface Op {
  op: string;
  [k: string]: unknown;
}

// ---- accounts on GitHub and GitLab ---------------------------------------------

export type ConnectionKind = "github" | "gitlab";

export interface Connection {
  id: string;
  kind: ConnectionKind;
  url: string;
  login: string;
  name: string;
  method: "token" | "cli";
  useGit: boolean;
}

/** The page that creates a token on one server, and whether gh or glab is signed in to it. */
export interface ConnectOptions {
  url: string;
  cli: string;
  cliFound: boolean;
  cliReady: boolean;
  tokenUrl: string;
}

export interface RemoteRepo {
  fullName: string;
  name: string;
  about?: string;
  private?: boolean;
  archived?: boolean;
  updated?: string;
}

export interface CloneJob {
  id: string;
  status: "running" | "done" | "error";
  progress?: string;
  error?: string;
  repoId?: string;
}

// ---- AI (command line tools on this Mac) ---------------------------------------

export interface AiModel {
  id: string;
  name: string;
}

export interface AiProvider {
  id: string;
  name: string;
  installed: boolean;
  loggedIn: boolean;
  version?: string;
  hint?: string;
  models: AiModel[];
  acp?: boolean; // added by the user
  canLogin?: boolean;
}

/** An ACP agent GitDeck knows how to start. */
export interface AiPreset {
  id: string;
  name: string;
  about: string;
  install: string;
  installed: boolean;
}

export interface AiSettings {
  provider: string; // "" = the first one that is ready
  model: string;
  lang: "en" | "fa";
  style: "auto" | "conventional" | "plain";
}

export interface AiInfo {
  providers: AiProvider[];
  settings: AiSettings;
  presets: AiPreset[];
  customAllowed: boolean;
}

export interface AiRequest {
  task: "commit-message" | "review";
  mode?: "brief" | "full";
  target?: string; // "work" or a commit hash
  refresh?: boolean;
}

export interface AiResult {
  text: string;
  risk?: "low" | "medium" | "high";
  provider: string;
  providerId: string;
  model: string;
  ms: number;
  filesShown: number;
  filesTotal: number;
  skipped?: string[];
  truncated?: boolean;
  cached?: boolean;
  hash?: string;
  source?: string;
  findings?: AiFinding[];
  checked?: boolean;
  seen?: AiSeen;
}

/** A finding of the review; verified means its quoted line was found in the code. */
export interface AiFinding {
  kind: "definite" | "question";
  text: string;
  file?: string;
  line?: number;
  quote?: string;
  verified: boolean;
  where?: "diff" | "file";
}

export interface AiSeenFile {
  path: string;
  status: string;
  add: number;
  del: number;
  kind: "code" | "test" | "docs";
  state: "full" | "cut" | "skipped";
  reason?: string;
  context?: "function" | "lines";
  bytes?: number;
}

export interface AiDoc {
  path: string;
  kind: string;
  bytes: number;
  sent: number;
  truncated?: boolean;
  unverified?: boolean;
  note?: string;
}

export interface AiSeen {
  files: AiSeenFile[];
  docs: AiDoc[];
  docsOff?: boolean;
  readCut?: boolean;
  promptBytes: number;
}

// ---- the review context file (.gitdeck/review.md) ------------------------------

export interface ContextWarning {
  code: string;
  message: string;
  line?: number;
}

export interface ContextView {
  path: string;
  exists: boolean;
  content: string;
  hash: string;
  template: string;
  sendDocs: boolean;
  ignored: boolean;
  warnings: ContextWarning[];
  maxBytes: number;
}

export interface ContextDraft {
  content: string;
  files: { path: string; bytes: number; truncated?: boolean }[];
  warnings: ContextWarning[];
  provider: string;
  providerId: string;
  model: string;
  ms: number;
}

export interface TreeEntry {
  name: string;
  path: string;
  type: "dir" | "file" | "link" | "submodule";
  size?: number;
}

export interface TreeResp {
  rev: string;
  path: string;
  entries: TreeEntry[];
  unborn?: boolean;
}

export interface FileList {
  rev: string;
  files: string[];
  more?: boolean;
}

export interface FileContent {
  path: string;
  rev: string;
  size: number;
  binary?: boolean;
  truncated?: boolean;
  content?: string;
  image?: string;
}
