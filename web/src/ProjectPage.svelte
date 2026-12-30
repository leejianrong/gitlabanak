<script lang="ts">
  import { commitsLink, mrsLink, pipelineLink, pipelinesLink, treeLink } from "./routes";
  import { statusMark } from "./status";
  import { session } from "./session.svelte";
  import type { Pipeline, Project } from "./types";

  let { id }: { id: number } = $props();

  const load = (id: number) =>
    Promise.all([
      session.api.get<Project>(`/projects/${id}`),
      session.api.get<Pipeline[]>(`/projects/${id}/pipelines?per_page=5`).catch(() => [] as Pipeline[]), // a guest may not list pipelines
    ]);
</script>

{#key id}
  {#await load(id)}
    <p class="muted">Loading…</p>
  {:then [project, pipelines]}
    <p><a href="/">Projects</a> / {project.path_with_namespace}</p>
    <h1>{project.name}</h1>
    <dl>
      <dt>Default branch</dt>
      <dd><code>{project.default_branch}</code></dd>
      <dt>Files</dt>
      <dd><a href={treeLink(project.id, project.default_branch)}>Browse {project.default_branch}</a></dd>
      <dt>History</dt>
      <dd><a href={commitsLink(project.id, project.default_branch)}>Commits on {project.default_branch}</a></dd>
      <dt>Merge requests</dt>
      <dd><a href={mrsLink(project.id)}>Open merge requests</a></dd>
      <dt>Branches</dt>
      <dd><a href="/projects/{project.id}/protected_branches">Protected branches</a></dd>
      <dt>People</dt>
      <dd><a href="/projects/{project.id}/members">Members</a></dd>
      <dt>Clone</dt>
      <dd><code>git clone {project.http_url_to_repo}</code></dd>
    </dl>
    <h2>Recent pipelines <small><a href={pipelinesLink(project.id)}>all</a></small></h2>
    {#if pipelines.length === 0}
      <p class="muted">No pipelines yet.</p>
    {:else}
      <ul>
        {#each pipelines as pl (pl.id)}
          <li><a href={pipelineLink(project.id, pl.id)}>#{pl.id}</a> {statusMark(pl.status)} <code>{pl.ref}</code></li>
        {/each}
      </ul>
    {/if}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}
