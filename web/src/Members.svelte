<script lang="ts">
  import { session } from "./session.svelte";
  import { roleName, roles } from "./status";
  import type { AccountUser, Member } from "./types";

  /** base is "/groups/3" or "/projects/100"; manageAt is the level that may change members. */
  let { base, manageAt }: { base: string; manageAt: number } = $props();

  let username = $state("");
  let level = $state(30);
  let error = $state("");
  let version = $state(0);

  const load = (_v: number) => session.api.get<Member[]>(`${base}/members?per_page=100`);
  const canManage = (all: Member[]) =>
    !!session.user?.is_admin || (all.find((m) => m.id === session.user?.id)?.access_level ?? 0) >= manageAt;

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
      const found = await session.api.get<AccountUser[]>(`/users?username=${encodeURIComponent(username)}`);
      if (found.length === 0) throw new Error(`No user named ${username}`);
      await session.api.send("POST", `${base}/members`, { user_id: found[0].id, access_level: level });
      username = "";
    });
  };
  const change = (m: Member, to: number) => run(() => session.api.send("PUT", `${base}/members/${m.id}`, { access_level: to }));
  const remove = (m: Member) => run(() => session.api.send("DELETE", `${base}/members/${m.id}`));
</script>

<h2>Members</h2>
{#if error}<p role="alert" class="error">{error}</p>{/if}
{#key version}
  {#await load(version)}
    <p class="muted">Loading…</p>
  {:then all}
    <table>
      <thead><tr><th>User</th><th>Role</th><th></th></tr></thead>
      <tbody>
        {#each all as m (m.id)}
          <tr>
            <td>{m.username}</td>
            <td>
              {#if canManage(all)}
                <select value={m.access_level} aria-label={`Role of ${m.username}`} onchange={(e) => change(m, Number(e.currentTarget.value))}>
                  {#each roles as r (r.level)}<option value={r.level}>{r.name}</option>{/each}
                </select>
              {:else}{roleName(m.access_level)}{/if}
            </td>
            <td>{#if canManage(all)}<button onclick={() => remove(m)}>Remove</button>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if canManage(all)}
      <form onsubmit={add}>
        <label>Username <input bind:value={username} required /></label>
        <label>Role
          <select bind:value={level}>{#each roles as r (r.level)}<option value={r.level}>{r.name}</option>{/each}</select>
        </label>
        <button type="submit">Add member</button>
      </form>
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
    margin-top: 1rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  th,
  td {
    text-align: left;
    padding: 0.25rem 0.75rem 0.25rem 0;
  }
</style>
