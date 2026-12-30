<script lang="ts">
  import Members from "./Members.svelte";

  let { id }: { id: number } = $props();
</script>

<p><a href="/projects/{id}">Project</a> / Members</p>
{#key id}<Members base={`/projects/${id}`} manageAt={40} />{/key}
