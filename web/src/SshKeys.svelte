<script lang="ts">
  import { session } from "./session.svelte";
  import type { SshKey } from "./types";

  let title = $state("");
  let key = $state("");
  let error = $state("");
  let version = $state(0);

  const load = (_v: number) => session.api.get<SshKey[]>("/user/keys?per_page=100");

  async function run(op: () => Promise<unknown>) {
    error = "";
    try {
      await op();
      version++;
    } catch (e) {
      error = (e as Error).message;
    }
  }
  const add = (e: SubmitEvent) => {
    e.preventDefault();
    return run(async () => {
      await session.api.send("POST", "/user/keys", { title, key });
      title = key = "";
    });
  };
  const remove = (k: SshKey) => run(() => session.api.send("DELETE", `/user/keys/${k.id}`));
</script>

<h2>SSH keys</h2>
<form onsubmit={add}>
  <label>Title <input bind:value={title} required /></label>
  <label class="wide">Public key <textarea bind:value={key} rows="3" placeholder="ssh-ed25519 AAAA… you@host" required></textarea></label>
  <button type="submit">Add key</button>
</form>
{#if error}<p role="alert" class="error">{error}</p>{/if}
{#key version}
  {#await load(version)}
    <p class="muted">Loading…</p>
  {:then keys}
    {#if keys.length === 0}
      <p class="muted">No keys.</p>
    {:else}
      <table>
        <thead><tr><th>Title</th><th>Fingerprint</th><th>Added</th><th></th></tr></thead>
        <tbody>
          {#each keys as k (k.id)}
            <tr>
              <td>{k.title}</td>
              <td><code>{k.fingerprint_sha256}</code></td>
              <td>{new Date(k.created_at).toLocaleDateString()}</td>
              <td><button onclick={() => remove(k)}>Remove</button></td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {:catch err}
    <p role="alert" class="error">{err.message}</p>
  {/await}
{/key}

<style>
  form {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    align-items: end;
    margin-bottom: 1rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  .wide {
    flex: 1;
    min-width: 20rem;
  }
  th,
  td {
    text-align: left;
    padding: 0.25rem 0.75rem 0.25rem 0;
  }
</style>
