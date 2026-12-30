<script lang="ts">
  import { session } from "./session.svelte";
  import { branchLevels } from "./status";
  import type { Project, Protected } from "./types";

  let { id }: { id: number } = $props();

  let name = $state("");
  let push = $state(40);
  let merge = $state(30);
  let error = $state("");
  let version = $state(0);

  // maintainers (level 40) change rules; everyone who can see the project reads them
  const load = async (id: number, _v: number) => {
    const [project, rules] = await Promise.all([
      session.api.get<Project>(`/projects/${id}`),
      session.api.get<Protected[]>(`/projects/${id}/protected_branches?per_page=100`),
    ]);
    return { rules, edit: (project.permissions?.project_access?.access_level ?? 0) >= 40 };
  };
  const level = (l: { access_level: number }[]) => l[0]?.access_level ?? 0;
  const levelName = (l: number) => branchLevels.find((x) => x.level === l)?.name ?? String(l);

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
      await session.api.send("POST", `/projects/${id}/protected_branches`, { name, push_access_level: push, merge_access_level: merge });
      name = "";
    });
  };
  const patch = (r: Protected, body: object) => run(() => session.api.send("PATCH", `/projects/${id}/protected_branches/${encodeURIComponent(r.name)}`, body));
  const remove = (r: Protected) => run(() => session.api.send("DELETE", `/projects/${id}/protected_branches/${encodeURIComponent(r.name)}`));
</script>

<p><a href="/projects/{id}">Project</a> / Protected branches</p>
<h1>Protected branches</h1>
{#if error}<p role="alert" class="error">{error}</p>{/if}
{#key `${id}\n${version}`}
  {#await load(id, version)}
    <p class="muted">Loading…</p>
  {:then { rules, edit }}
    {#if rules.length === 0}
      <p class="muted">No branch is protected, so anyone who can write to the project can push to any branch.</p>
    {:else}
      <table>
        <thead><tr><th>Branch</th><th>Push</th><th>Merge</th><th>Force push</th><th></th></tr></thead>
        <tbody>
          {#each rules as r (r.name)}
            <tr>
              <td><code>{r.name}</code></td>
              <td>
                {#if edit}
                  <select aria-label={`Who may push to ${r.name}`} value={level(r.push_access_levels)} onchange={(e) => patch(r, { push_access_level: Number(e.currentTarget.value) })}>
                    {#each branchLevels as l (l.level)}<option value={l.level}>{l.name}</option>{/each}
                  </select>
                {:else}{levelName(level(r.push_access_levels))}{/if}
              </td>
              <td>
                {#if edit}
                  <select aria-label={`Who may merge into ${r.name}`} value={level(r.merge_access_levels)} onchange={(e) => patch(r, { merge_access_level: Number(e.currentTarget.value) })}>
                    {#each branchLevels as l (l.level)}<option value={l.level}>{l.name}</option>{/each}
                  </select>
                {:else}{levelName(level(r.merge_access_levels))}{/if}
              </td>
              <td>
                {#if edit}
                  <input type="checkbox" aria-label={`Allow force push to ${r.name}`} checked={r.allow_force_push} onchange={(e) => patch(r, { allow_force_push: e.currentTarget.checked })} />
                {:else}{r.allow_force_push ? "Allowed" : "No"}{/if}
              </td>
              <td>{#if edit}<button onclick={() => remove(r)}>Unprotect</button>{/if}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
    {#if edit}
      <h2>Protect a branch</h2>
      <form onsubmit={add}>
        <label>Branch or pattern <input bind:value={name} placeholder="release/*" required /></label>
        <label>Push
          <select bind:value={push}>{#each branchLevels as l (l.level)}<option value={l.level}>{l.name}</option>{/each}</select>
        </label>
        <label>Merge
          <select bind:value={merge}>{#each branchLevels as l (l.level)}<option value={l.level}>{l.name}</option>{/each}</select>
        </label>
        <button type="submit">Protect</button>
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
