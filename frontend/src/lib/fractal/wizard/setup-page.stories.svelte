<!-- The page around a wizard, before the wizard can start and with one. -->
<script module lang="ts">
  import { Link } from '@prusa/connect-ui/data';
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { fractalAnswers, setupLinkOf } from '../../../test/fractal-samples';
  import { problem, type Routes, stubClient } from '../../../test/stub';
  import SetupPage from './setup-page.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Setup Page',
    component: SetupPage,
  });

  const linkOver = (routes: Routes = {}, allowed = true): Link =>
    new Link(
      stubClient({
        ...fractalAnswers({ link: setupLinkOf(), allowed }),
        ...routes,
      }).client,
    );
  const LINKS = 'GET /api/v1/links';
</script>

{#snippet page(link: Link)}
  <SetupPage {link} title="Connect to a server">
    <p>The wizard</p>
  </SetupPage>
{/snippet}

<Story name="Loading" asChild>
  {@render page(linkOver({ [LINKS]: () => new Promise(() => undefined) }))}
</Story>

<Story name="Failed" asChild>
  {@render page(linkOver({ [LINKS]: problem(500, 'core.api/INTERNAL') }))}
</Story>

<Story name="Refused" asChild>
  {@render page(linkOver({}, false))}
</Story>

<Story name="Declared In A File" asChild>
  {@render page(
    linkOver(
      fractalAnswers({
        link: setupLinkOf(
          {},
          {
            enabled: false,
            declared_in_file: '/etc/prusa-connect/config.yaml',
          },
        ),
      }),
    ),
  )}
</Story>

<Story name="Ready" asChild>
  {@render page(linkOver())}
</Story>
