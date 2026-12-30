<script lang="ts">
  import Actions from "./Actions.svelte";
  import { jobLink, pipelinesLink } from "./routes";
  import { session } from "./session.svelte";
  import { byStage, statusMark } from "./status";
  import type { Job, Pipeline, Project } from "./types";

  let { id, pid }: { id: number; pid: number } = $props();

  let version = $state(0); // bumped after retry or cancel to reload
  const load = (id: number, pid: number, _v: number) =>
    Promise.all([
      session.api.get<Project>(`/projects/${id}`),
      session.api.get<Pipeline>(`/projects/${id}/pipelines/${pid}`),
      session.api.get<Job[]>(`/projects/${id}/pipelines/${pid}/jobs?per_page=100`),
    ]);
</script>

{#key `${id}\n${pid}\n${version}`}
  {#await load(id, pid, version)}
    <p class="muted">Loading…</p>
  {:then [project, pl, jobs]}
    <p><a href="/projects/{id}">Project</a> / <a href={pipelinesLink(id)}>Pipelines</a> / #{pl.id}</p>
    <h1>Pipeline #{pl.id} {statusMark(pl.status)}</h1>
    <p class="muted"><code>{pl.ref}</code> · {pl.sha.slice(0, 8)}</p>
    <Actions level={project.permissions?.project_access?.access_level} base={`/projects/${id}/pipelines/${pid}`} status={pl.status} done={() => version++} />
    {#each byStage(jobs) as g (g.stage)}
      <h2>{g.stage}</h2>
      <ul>
        {#each g.jobs as j (j.id)}
          <li><a href={jobLink(id, j.id)}>{j.name}</a> {statusMark(j.status)}</li>
        {/each}
      </ul>
    {/each}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}
