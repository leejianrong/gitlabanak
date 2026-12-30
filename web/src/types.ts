export interface Project {
  id: number;
  name: string;
  path_with_namespace: string;
  default_branch: string;
  http_url_to_repo: string;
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
