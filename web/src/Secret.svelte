<script lang="ts">
  let { label, value }: { label: string; value: string } = $props();
</script>

<div class="secret" role="status">
  <p><strong>{label}</strong> It is shown once and cannot be read again, so copy it now.</p>
  <code>{value}</code>
</div>

<style>
  .secret {
    border: 1px solid #bf8700;
    background: #fff8c5;
    border-radius: 6px;
    padding: 0.5rem 0.75rem;
    overflow-wrap: anywhere;
  }
</style>
