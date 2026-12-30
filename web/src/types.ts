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
