<!-- What waits on the page behind a navigation item. -->
<script lang="ts">
  import { Badge } from '../../primitives';
  import type { NavCount } from '../../slots';

  const {
    count,
    corner = false,
  }: {
    count: NavCount;
    /** Drawn over the corner of the glyph, where there is no room for a label. */
    corner?: boolean;
  } = $props();
</script>

<Badge
  variant={count.tone ?? 'warning'}
  numeric
  aria-hidden="true"
  data-part="nav-count"
  class={corner ? 'absolute end-0 top-0 px-1 py-0' : 'ms-auto'}
  >{count.value}</Badge
>
<span class="sr-only">{count.label}</span>
