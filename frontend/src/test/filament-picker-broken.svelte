<!-- A `filament-picker` that throws while it renders, for the boundary test. -->
<script lang="ts">
  const reading = $derived.by((): string => {
    throw new Error('this picker is broken');
  });
</script>

<p>{reading}</p>
