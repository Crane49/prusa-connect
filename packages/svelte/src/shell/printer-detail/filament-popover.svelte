<!--
  The popover a filament picker opens in: under a position chip, and in the
  Filament menu when an extension draws its picker there. The sizes of both
  are here and nowhere else.

  A picker marks what it shows. `data-material-picker` is the list of
  materials, which needs more width than a form. `data-picker-expanded` is a
  view with its details open, which lie beside it on a wide screen and under
  it on a narrow one.

  A menu that draws its own controls around the picker marks the picker's
  place with `data-picker-slot`. On a narrow screen that menu scrolls.
-->
<script lang="ts">
  import { PopoverContent } from '../../primitives';
  import type { PopoverContentProps } from '../../primitives/popover/types';

  let {
    sized = true,
    class: className,
    ...rest
  }: PopoverContentProps & {
    /** Off, this is a plain popover: the menu draws no picker now. */
    sized?: boolean;
  } = $props();
</script>

<PopoverContent
  {...rest}
  class={[
    sized && 'filament-picker max-h-filament-picker overflow-hidden',
    className,
  ]}
/>

<style>
  :global(.filament-picker) {
    inline-size: min(var(--spacing-picker-popover), calc(100vw - 1rem));
  }

  :global(.filament-picker:has([data-material-picker])) {
    inline-size: min(var(--spacing-picker-popover-list), calc(100vw - 1rem));
  }

  @media (min-width: 44rem) {
    :global(.filament-picker:has([data-picker-expanded])) {
      inline-size: min(var(--spacing-picker-popover-open), calc(100vw - 1rem));
      max-block-size: min(
        calc(100dvh - 1rem),
        var(--bits-popover-content-available-height, 80dvh)
      );
    }

    :global(
      .filament-picker:has([data-material-picker][data-picker-expanded])
    ) {
      inline-size: min(
        var(--spacing-picker-popover-list-open),
        calc(100vw - 1rem)
      );
    }
  }

  @media (width < 44rem) {
    /* The bottom bar of a narrow screen lies over the page, and the room
       bits-ui reports does not count it. */
    :global(.filament-picker) {
      max-block-size: min(
        43rem,
        calc(100dvh - 4.5rem),
        calc(var(--bits-popover-content-available-height, 80dvh) - 3.75rem)
      );
    }

    /* The stacked panel can use the viewport above the bottom bar when neither
       side of its trigger fits. bits-ui writes the wrapper's position as an inline style,
       which only `!important` outranks. */
    :global(
      [data-bits-floating-content-wrapper]:has(
        > .filament-picker [data-picker-expanded]
      )
    ) {
      position: fixed !important;
      inset: calc(50% - 1.75rem) auto auto 50% !important;
      transform: translate(-50%, -50%) !important;
    }

    :global(.filament-picker:has([data-picker-expanded])) {
      max-block-size: calc(100dvh - 4.5rem);
    }

    /* A phone has no room for a menu's own controls and a picker that gives
       way to them: the picker's list shrinks to nothing and its buttons lie
       over the menu's. So the menu scrolls and the picker keeps its height. */
    :global(.filament-picker:has(> [data-picker-slot])) {
      overflow-y: auto;
    }

    :global(.filament-picker > [data-picker-slot]) {
      flex-shrink: 0;
    }
  }
</style>
