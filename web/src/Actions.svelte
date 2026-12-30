<script lang="ts">
  import { canRun, isLive } from "./status";
  import { session } from "./session.svelte";

  let { level, base, status, done }: { level: number | undefined; base: string; status: string; done: (result: { id: number }) => void } = $props();

  let error = $state("");
  async function act(verb: "retry" | "cancel") {
    error = "";
    try {
      done(await session.api.send<{ id: number }>("POST", `${base}/${verb}`));
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

<!-- a reporter cannot run jobs, so the buttons are not shown at all -->
{#if canRun(level)}
  <p>
    <button onclick={() => act("retry")} disabled={isLive(status)}>Retry</button>
    <button onclick={() => act("cancel")} disabled={!isLive(status)}>Cancel</button>
  </p>
  {#if error}<p role="alert" class="error">{error}</p>{/if}
{/if}
