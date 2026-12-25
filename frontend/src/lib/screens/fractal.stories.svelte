<!-- Every state of the Fractal page (ADR-20261222-ayn). -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { failed, pending, refused } from '../../../test/story/api';
  import AppAt from '../../../test/story/app-at.svelte';
  import {
    fractalAnswers,
    LARGE_LINK,
    largeNodes,
    linkOf,
    nodeOf,
    NODES,
    setupLinkOf,
    refusedAs,
  } from '../../test/fractal-samples';
  import { json } from '../../test/stub';
  import { fractalHref, PATHS } from '../routes';

  const { Story } = defineMeta({ title: 'Screens/Fractal' });

  const MAP = fractalHref('map');
  const LINKS = 'GET /api/v1/links';
  const none = json(200, { items: [] });
</script>

<Story name="Loading" asChild>
  <AppAt path={PATHS.fractal} overrides={{ [LINKS]: pending }} />
</Story>

<Story name="Failed" asChild>
  <AppAt path={PATHS.fractal} overrides={{ [LINKS]: failed() }} />
</Story>

<Story name="Refused" asChild>
  <AppAt path={PATHS.fractal} overrides={{ [LINKS]: refused() }} />
</Story>

<!-- The server has no link and the person may configure one. -->
<Story name="Empty" asChild>
  <AppAt path={PATHS.fractal} overrides={{ [LINKS]: none }} />
</Story>

<!-- The server shows the person no link, and they may not configure one. -->
<Story name="Not Allowed" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={{ ...fractalAnswers({ allowed: false }), [LINKS]: none }}
  />
</Story>

<!-- One server works, one lost its connection and one waits for approval. -->
<Story name="Small Network" asChild>
  <AppAt path={PATHS.fractal} overrides={fractalAnswers()} />
</Story>

<Story name="Map" asChild>
  <AppAt path={MAP} overrides={fractalAnswers()} />
</Story>

<Story name="Map Of Four Hundred Servers" asChild>
  <AppAt
    path={MAP}
    overrides={fractalAnswers({ link: LARGE_LINK, nodes: largeNodes() })}
  />
</Story>

<Story name="Many Servers Waiting" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({
      link: linkOf({
        nodes: Array.from({ length: 12 }, (_, at) =>
          nodeOf(`branch-${String(at + 1)}`, {
            admission: at % 2 === 0 ? 'pending' : 'admitted',
          }),
        ),
      }),
    })}
  />
</Story>

<Story name="Four Hundred Servers" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({ link: LARGE_LINK, nodes: largeNodes() })}
  />
</Story>

<Story name="Connection Above Lost" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({
      link: linkOf({
        uplink: {
          state: 'lost',
          address: 'nats://hq.example:4222',
          connected_at: '2026-12-20T08:15:00Z',
        },
        nodes: [nodeOf('lab')],
      }),
    })}
  />
</Story>

<Story name="Waiting For The Server Above" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({
      link: linkOf({
        node_path: '',
        procedure: refusedAs('waiting'),
        uplink: {
          state: 'denied',
          address: 'nats://hq.example:4222',
        },
        nodes: [],
      }),
      nodes: { node: 'brno', items: [] },
    })}
  />
</Story>

<!-- The person sees the network and may change nothing. -->
<Story name="Read Only" asChild>
  <AppAt path={PATHS.fractal} overrides={fractalAnswers({ allowed: false })} />
</Story>

<Story name="Servers Further Below Failed" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={{
      ...fractalAnswers({ nodes: NODES }),
      'GET /api/v1/modules/com.github.aux.prusa3d.fractal-link/nodes': failed(),
    }}
  />
</Story>

<Story name="Switched Off" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({
      link: linkOf({ enabled: false, running: false, nodes: [] }),
    })}
  />
</Story>

<!-- The configuration file declares it, so the page can change nothing. -->
<Story name="Switched Off In A File" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({
      link: linkOf({
        enabled: false,
        running: false,
        nodes: [],
        declared_in_file: '/etc/prusa-connect/config.yaml',
      }),
    })}
  />
</Story>

<Story name="Running From A File" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({
      link: linkOf({ declared_in_file: '/etc/prusa-connect/config.yaml' }),
    })}
  />
</Story>

<!-- It joins no server above, and the servers below do not reach it. -->
<Story name="Top Server Not Running" asChild>
  <AppAt
    path={PATHS.fractal}
    overrides={fractalAnswers({
      link: setupLinkOf(
        { address: 'hq.example.com' },
        { running: false, node_id: 'hq', node_path: 'hq' },
      ),
    })}
  />
</Story>
