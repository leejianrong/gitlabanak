<script lang="ts">
  import Actions from "./Actions.svelte";
  import { router } from "./router.svelte";
  import { jobLink, pipelineLink } from "./routes";
  import { session } from "./session.svelte";
  import { isLive, statusMark } from "./status";
  import type { Job, Project } from "./types";

  let { id, jid }: { id: number; jid: number } = $props();

  let job = $state<Job | null>(null);
  let project = $state<Project | null>(null);
  let trace = $state("");
  let error = $state("");

  // Polls while the job has output to come, then does one last fetch when it ends.
  $effect(() => {
    const [pid, j] = [id, jid];
    job = null;
    trace = "";
    let stop = false;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const [nj, text] = await Promise.all([
          session.api.get<Job>(`/projects/${pid}/jobs/${j}`),
          session.api.text(`/projects/${pid}/jobs/${j}/trace`).catch(() => ""), // a reporter may not read traces
        ]);
        if (stop) return;
        job = nj;
        trace = text;
        project ??= await session.api.get<Project>(`/projects/${pid}`);
        if (isLive(nj.status)) timer = setTimeout(tick, 2000);
      } catch (e) {
        if (!stop) error = (e as Error).message;
      }
    };
    void tick();
    return () => {
      stop = true;
      clearTimeout(timer);
    };
  });
</script>

{#if error}
  <p role="alert" class="error">{error}</p>
{:else if !job}
  <p class="muted">Loading…</p>
{:else}
  <p><a href="/projects/{id}">Project</a> / <a href={pipelineLink(id, job.pipeline.id)}>Pipeline #{job.pipeline.id}</a> / {job.name}</p>
  <h1>{job.name} {statusMark(job.status)}</h1>
  <p class="muted">stage {job.stage}{job.duration ? ` · ${Math.round(job.duration)} s` : ""}</p>
  {#if project}
    <Actions level={project.permissions?.project_access?.access_level} base={`/projects/${id}/jobs/${jid}`} status={job.status} done={(r) => router.go(jobLink(id, r.id))} />
  {/if}
  {#if job.artifacts_file}
    <p><a href={`/api/v4/projects/${id}/jobs/${jid}/artifacts`}>Download artifacts</a> ({job.artifacts_file.size} B)</p>
  {/if}
  <!-- text, never markup -->
  <pre class="trace">{trace || "(no output yet)"}</pre>
{/if}

<style>
  .trace {
    overflow: auto;
    padding: 0.75rem;
    background: #1f2328;
    color: #e6edf3;
    border-radius: 6px;
    max-height: 70vh;
  }
</style>
