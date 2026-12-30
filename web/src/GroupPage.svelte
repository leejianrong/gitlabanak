<script lang="ts">
  import Members from "./Members.svelte";
  import { session } from "./session.svelte";
  import type { Group } from "./types";

  let { id }: { id: number } = $props();
  const load = (id: number) => session.api.get<Group>(`/groups/${id}`);
</script>

{#key id}
  {#await load(id)}
    <p class="muted">Loading…</p>
  {:then g}
    <p><a href="/groups">Groups</a> / {g.full_path}</p>
    <h1>{g.full_path}</h1>
    <p><a href={`/projects/new?namespace=${g.id}`}>New project in this group</a></p>
    <Members base={`/groups/${g.id}`} manageAt={50} />
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}
