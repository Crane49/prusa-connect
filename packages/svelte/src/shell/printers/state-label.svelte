<!--
  The words of a printer's state badge. A printer that stopped reporting also
  says since when: the badge's title shows it to a pointer, and this text
  reads it to a screen reader, since a title on a badge reaches neither a
  keyboard nor most screen readers.
-->
<script lang="ts">
  let {
    label,
    since,
  }: {
    label: string;
    /** The badge's title, when there is one. */
    since: string | undefined;
  } = $props();
</script>

{#if since === undefined}
  {label}
{:else}
  <span aria-hidden="true">{label}</span><span class="sr-only">{since}</span>
{/if}
