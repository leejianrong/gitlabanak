export interface Project {
  id: number;
  name: string;
  path_with_namespace: string;
  default_branch: string;
  http_url_to_repo: string;
  permissions?: { project_access?: { access_level: number } };
}

export interface Job {
  id: number;
  name: string;
  stage: string;
  status: string;
  allow_failure: boolean;
  duration: number | null;
  artifacts_file: { filename: string; size: number } | null;
  pipeline: { id: number; ref: string; sha: string; status: string };
}

export interface Pipeline {
  id: number;
  iid: number;
  ref: string;
  status: string;
  sha: string;
  created_at: string;
}

export interface TreeItem {
  id: string;
  name: string;
  type: "tree" | "blob" | "commit";
  path: string;
}

export interface Named {
  name: string;
}

export interface RepoFile {
  file_name: string;
  file_path: string;
  size: number;
  content: string;
}

export interface Commit {
  id: string;
  short_id: string;
  title: string;
  message: string;
  author_name: string;
  committed_date: string;
  parent_ids: string[];
}

export interface FileDiff {
  old_path: string;
  new_path: string;
  new_file: boolean;
  deleted_file: boolean;
  renamed_file: boolean;
  binary: boolean;
  diff: string;
}

export interface MergeRequest {
  iid: number;
  title: string;
  description: string;
  state: "opened" | "closed" | "merged";
  source_branch: string;
  target_branch: string;
  created_at: string;
}

export interface AccessToken {
  id: number;
  name: string;
  scopes: string[];
  active: boolean;
  created_at: string;
}

export interface AccountUser {
  id: number;
  username: string;
  name: string;
  state: string;
  is_admin: boolean;
}

export interface Group {
  id: number;
  full_path: string;
}

export interface AuditEvent {
  id: number;
  created_at: string;
  author_id: number;
  method: string;
  path: string;
  status: number;
}

export interface Member {
  id: number;
  username: string;
  name: string;
  access_level: number;
}

export interface Protected {
  name: string;
  push_access_levels: { access_level: number }[];
  merge_access_levels: { access_level: number }[];
  allow_force_push: boolean;
}

export interface SshKey {
  id: number;
  title: string;
  fingerprint_sha256: string;
  created_at: string;
}
