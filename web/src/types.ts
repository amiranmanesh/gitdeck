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

export interface StateResp {
  version: string;
  workspaces: Workspace[];
  repos: RepoView[];
  scanning: boolean;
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
