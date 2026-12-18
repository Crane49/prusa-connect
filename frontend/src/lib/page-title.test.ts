import { beforeEach, describe, expect, it } from 'vitest';

import { paramsOf } from '@prusa/connect-ui/router';

import { startLocale } from './i18n';
import { documentTitle, pageTitle, type TitleNames } from './page-title';
import { PATHS } from './routes';

const names: TitleNames = {
  printer: (id) => ({ p1: 'Workshop MK4' })[id],
  person: (id) => ({ u1: 'Jana' })[id],
  dashboard: (id) => (id === 3 ? 'Floor' : undefined),
  module: (namespace) => (namespace === 'cam' ? 'Camera' : undefined),
  modulePage: (namespace, path) =>
    namespace === 'cam' && path === 'wall' ? 'Camera wall' : undefined,
  storage: (id) => (id === 'local' ? 'This server' : undefined),
  answers: () => true,
  dashboardsOn: () => true,
  diagnosticsOn: () => true,
  upgradesOn: () => true,
  homeOnDashboard: () => false,
  homeDashboard: () => undefined,
  fleetHome: () => false,
};

const nothing: TitleNames = {
  printer: () => undefined,
  person: () => undefined,
  dashboard: () => undefined,
  module: () => undefined,
  modulePage: () => undefined,
  storage: () => undefined,
  answers: () => true,
  dashboardsOn: () => true,
  diagnosticsOn: () => true,
  upgradesOn: () => true,
  homeOnDashboard: () => false,
  homeDashboard: () => undefined,
  fleetHome: () => false,
};

// The title of an address, as the app derives it from the matched pattern.
const titleOf = (
  pattern: string,
  path: string,
  among: TitleNames = names,
): string | undefined => pageTitle(pattern, paramsOf(pattern, path), among);

beforeEach(() => {
  startLocale(['en']);
});

describe('the page part of the tab title', () => {
  it('names a page that has one fixed name', () => {
    expect(titleOf(PATHS.printers, '/printers')).toBe('Printers');
    expect(titleOf(PATHS.jobs, '/jobs')).toBe('Jobs');
    expect(titleOf(PATHS.settingsTokens, '/settings/tokens')).toBe(
      'API credentials',
    );
    expect(titleOf(PATHS.settingsServerHealth, '/settings/server/health')).toBe(
      'Health',
    );
  });

  it('has no title of its own for a page that redirects', () => {
    expect(titleOf(PATHS.home, '/')).toBeUndefined();
    expect(titleOf(PATHS.settingsServer, '/settings/server')).toBeUndefined();
    expect(titleOf(PATHS.settingsOldPeople, '/settings/users')).toBeUndefined();
    expect(
      titleOf(PATHS.settingsMaintenance, '/settings/maintenance'),
    ).toBeUndefined();
  });

  it('names a printer, and falls back when the fleet does not know it', () => {
    expect(titleOf(PATHS.printerDetail, '/printers/p1')).toBe('Workshop MK4');
    expect(titleOf(PATHS.printerDetailTab, '/printers/p1/files')).toBe(
      'Workshop MK4',
    );
    expect(titleOf(PATHS.printerDetail, '/printers/gone')).toBe('Printer');
    expect(titleOf(PATHS.printerDetail, '/printers/p1', nothing)).toBe(
      'Printer',
    );
  });

  it('puts the printer before Jobs on its own jobs page', () => {
    expect(titleOf(PATHS.printerJobs, '/jobs/printer/p1')).toBe(
      'Workshop MK4 · Jobs',
    );
    expect(titleOf(PATHS.printerJobs, '/jobs/printer/gone')).toBe('Jobs');
  });

  it('names a dashboard, a person, a storage and a module', () => {
    expect(titleOf(PATHS.dashboard, '/dashboards/3')).toBe('Floor');
    expect(titleOf(PATHS.dashboard, '/dashboards/9')).toBe('Dashboards');
    expect(titleOf(PATHS.personAccess, '/settings/people/u1')).toBe('Jana');
    expect(titleOf(PATHS.personAccess, '/settings/people/u2')).toBe('Person');
    expect(titleOf(PATHS.storageRoot, '/storage/local')).toBe('This server');
    expect(titleOf(PATHS.storageRoot, '/storage/usb')).toBe('Storage');
    expect(titleOf(PATHS.extensionDetail, '/settings/extensions/cam')).toBe(
      'Camera',
    );
    expect(
      titleOf(PATHS.extensionDetailTab, '/settings/extensions/cam/log'),
    ).toBe('Camera');
    expect(titleOf(PATHS.extensionDetail, '/settings/extensions/x')).toBe(
      'Extensions',
    );
  });

  it('names the dashboard that home draws in place', () => {
    const home: TitleNames = {
      ...names,
      homeOnDashboard: () => true,
      homeDashboard: () => 3,
    };

    expect(titleOf(PATHS.home, '/', home)).toBe('Floor');
    expect(titleOf(PATHS.home, '/', { ...home, homeDashboard: () => 9 })).toBe(
      'Dashboards',
    );
    expect(
      titleOf(PATHS.home, '/', { ...home, homeDashboard: () => undefined }),
    ).toBe('Dashboards');
  });

  it('names the dashboard the home dashboards address draws', () => {
    const drawn: TitleNames = { ...names, homeDashboard: () => 3 };

    expect(titleOf(PATHS.dashboards, '/dashboards', drawn)).toBe('Floor');
    expect(titleOf(PATHS.dashboards, '/dashboards')).toBe('Dashboards');
  });

  it('names the fleet dashboard where the person has no saved one', () => {
    const fleet: TitleNames = {
      ...names,
      homeOnDashboard: () => true,
      homeDashboard: () => 3,
      fleetHome: () => true,
    };

    expect(titleOf(PATHS.home, '/', fleet)).toBe('Overview');
    expect(titleOf(PATHS.dashboards, '/dashboards', fleet)).toBe('Overview');
    expect(titleOf(PATHS.dashboard, '/dashboards/3', fleet)).toBe('Floor');
  });

  it('says the page was not found where the setting behind a screen is off', () => {
    const noDiagnostics: TitleNames = { ...names, diagnosticsOn: () => false };
    const noUpgrades: TitleNames = { ...names, upgradesOn: () => false };

    expect(
      titleOf(
        PATHS.settingsDiagnostics,
        '/settings/diagnostics',
        noDiagnostics,
      ),
    ).toBe('Page not found');
    expect(
      titleOf(
        PATHS.settingsServerUpdates,
        '/settings/server/updates',
        noUpgrades,
      ),
    ).toBe('Page not found');
    expect(
      titleOf(
        PATHS.settingsServerBackups,
        '/settings/server/backups',
        noUpgrades,
      ),
    ).toBe('Page not found');
    expect(
      titleOf(PATHS.settingsServerUpdates, '/settings/server/updates'),
    ).toBe('Updates');
    expect(
      titleOf(
        PATHS.settingsServerHealth,
        '/settings/server/health',
        noUpgrades,
      ),
    ).toBe('Health');
  });

  it('says the page was not found where the screen drawn is the not-found one', () => {
    const off: TitleNames = { ...names, dashboardsOn: () => false };

    expect(titleOf(PATHS.dashboard, '/dashboards/x')).toBe('Page not found');
    expect(titleOf(PATHS.dashboard, '/dashboards/0')).toBe('Page not found');
    expect(titleOf(PATHS.dashboards, '/dashboards', off)).toBe(
      'Page not found',
    );
    expect(titleOf(PATHS.dashboard, '/dashboards/3', off)).toBe(
      'Page not found',
    );
    expect(
      titleOf(PATHS.tags, '/tags', { ...names, answers: () => false }),
    ).toBe('Page not found');
  });

  it('names a module page by the title it announced', () => {
    expect(titleOf(PATHS.modulePage, '/m/cam/wall')).toBe('Camera wall');
    expect(titleOf(PATHS.modulePage, '/m/cam/other')).toBe('Extensions');
  });

  it('names a file or folder by its last segment, decoded', () => {
    expect(
      titleOf(PATHS.storageFile, '/storage/local/file/a%2Fb%2Fc.gcode'),
    ).toBe('c.gcode');
    expect(titleOf(PATHS.storageFolder, '/storage/local/folder/a%2Fb%2F')).toBe(
      'b',
    );
    expect(titleOf(PATHS.storageFolder, '/storage/local/folder/%2F')).toBe(
      'Storage',
    );
    expect(
      titleOf(PATHS.storageFile, '/storage/local/file/my%20part.gcode'),
    ).toBe('my part.gcode');
  });

  it('says the page was not found for an address no pattern matches', () => {
    expect(pageTitle(undefined, {}, names)).toBe('Page not found');
    expect(pageTitle('/nowhere', {}, names)).toBe('Page not found');
    expect(pageTitle('toString', {}, names)).toBe('Page not found');
  });

  it('follows the language without a reload', () => {
    startLocale(['cs']);

    expect(titleOf(PATHS.printers, '/printers')).toBe('Tiskárny');
    expect(titleOf(PATHS.printerDetail, '/printers/gone')).toBe('Tiskárna');
  });
});

describe('the whole tab title', () => {
  it('joins the page and the server name', () => {
    expect(documentTitle('Printers', 'Workshop')).toBe('Printers – Workshop');
  });

  it('is the server name alone for a page with no title', () => {
    expect(documentTitle(undefined, 'Workshop')).toBe('Workshop');
    expect(documentTitle('', 'Workshop')).toBe('Workshop');
  });
});
