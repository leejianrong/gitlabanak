<script lang="ts">
  import { session } from "./session.svelte";
  import type { AuditEvent } from "./types";

  let { n }: { n: number } = $props();

  const load = (n: number) => session.api.page<AuditEvent>(`/audit_events?page=${n}&per_page=50`);
</script>

<h2>Audit log</h2>
{#key n}
  {#await load(n)}
    <p class="muted">Loading…</p>
  {:then { items, next }}
    <table>
      <thead><tr><th>Time</th><th>User</th><th>Request</th><th>Status</th></tr></thead>
      <tbody>
        {#each items as e (e.id)}
          <tr>
            <td>{new Date(e.created_at).toLocaleString()}</td>
            <td>{e.author_id}</td>
            <td><code>{e.method} {e.path}</code></td>
            <td>{e.status}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    <p>
      {#if n > 1}<a href={`/admin/audit${n > 2 ? `?page=${n - 1}` : ""}`}>Newer</a>{/if}
      {#if next}<a href={`/admin/audit?page=${next}`}>Older</a>{/if}
    </p>
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

<style>
  th,
  td {
    text-align: left;
    padding: 0.25rem 0.75rem 0.25rem 0;
  }
</style>
