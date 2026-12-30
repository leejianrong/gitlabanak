<script lang="ts">
  import { session } from "./session.svelte";
  import type { Project } from "./types";

  const projects = session.api.get<Project[]>("/projects");
</script>

<h1>Projects</h1>
<p><a href="/projects/new">New project</a></p>
{#await projects}
  <p class="muted">Loading…</p>
{:then list}
  {#if list.length === 0}
    <p>No projects yet, or none you have a role on.</p>
  {:else}
    <ul>
      {#each list as p (p.id)}
        <li><a href="/projects/{p.id}">{p.path_with_namespace}</a></li>
      {/each}
    </ul>
  {/if}
{:catch err}
  <p role="alert" class="error">{err.message}</p>
{/await}
