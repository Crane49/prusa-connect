<!--
  One action in a short numbered list, with its number in a round badge. A
  person who does the actions somewhere else, such as on the printer, looks
  back and finds their place by it. The number is drawn for the eye; the
  ordered list around it is what a screen reader counts.
-->
<script lang="ts">
  import type { NumberedStepProps } from './types';

  let { number, part, children }: NumberedStepProps = $props();
</script>

<li class="flex items-start gap-3 text-sm" data-part={part}>
  <span
    aria-hidden="true"
    class="flex size-6 shrink-0 items-center justify-center rounded-full bg-secondary text-xs font-semibold text-secondary-foreground tabular-nums"
  >
    {number}
  </span>
  <div class="flex min-w-0 flex-1 flex-col gap-2 pt-0.5">
    {@render children()}
  </div>
</li>
