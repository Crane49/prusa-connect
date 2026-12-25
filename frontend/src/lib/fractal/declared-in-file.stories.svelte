<!-- The notice of a server whose configuration file declares the network. -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import DeclaredInFile from './declared-in-file.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Declared In File',
    component: DeclaredInFile,
    args: { file: '/etc/prusa-connect/config.yaml', enabled: false },
  });
</script>

<Story name="Switched Off" />

<Story name="Switched On" args={{ enabled: true }} />
