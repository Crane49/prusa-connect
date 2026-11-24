import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ModuleHost } from '@prusa/connect-ui/slots';
import { Buddy3d } from './buddy3d.svelte';

const routes = vi.hoisted(() => ({
  controlCamera: vi.fn(),
  readStatus: vi.fn(),
  listCameras: vi.fn(),
}));
vi.mock('./api', () => ({
  apiOn: () => ({ routes, cameraType: 'test/buddy3d' }),
  said: () => undefined,
}));

const cameras = (timelapse: boolean) => ({
  items: [{ name: 'camera', status: { timelapse } }],
});
const store = () =>
  new Buddy3d({
    client: {},
    signal: new AbortController().signal,
  } as unknown as ModuleHost);
const deferred = <T>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
};

beforeEach(() => {
  vi.resetAllMocks();
  routes.readStatus.mockResolvedValue({ ready: true, listening: true });
  routes.controlCamera.mockResolvedValue(undefined);
  routes.listCameras.mockResolvedValue(cameras(false));
});

describe('Buddy3D store reads', () => {
  it('reads the timelapse start the module recorded', async () => {
    routes.listCameras.mockResolvedValue({
      items: [
        {
          name: 'camera',
          status: { timelapse: true, timelapse_since: '2026-11-26T10:00:00Z' },
        },
      ],
    });
    const value = store();
    await value.load();
    expect(value.timelapseSince('camera')).toBe(
      Date.parse('2026-11-26T10:00:00Z'),
    );
  });

  it('knows no start while the module reports none', async () => {
    routes.listCameras.mockResolvedValue(cameras(true));
    const value = store();
    await value.load();
    expect(value.timelapseSince('camera')).toBeUndefined();
    expect(value.timelapseSince('unknown')).toBeUndefined();
  });

  it('ignores an older response after a newer one', async () => {
    const old = deferred<ReturnType<typeof cameras>>();
    routes.listCameras.mockReturnValueOnce(old.promise);
    const value = store();
    const pending = value.load();
    routes.listCameras.mockResolvedValue(cameras(true));
    await value.load();
    old.resolve(cameras(false));
    await pending;
    expect(value.pairedAs('camera')?.status?.timelapse).toBe(true);
  });

  it('reads again after a command, whether or not it was taken', async () => {
    const value = store();
    routes.listCameras.mockResolvedValue(cameras(true));
    expect(await value.control('camera', { timelapse: true })).toBe(true);
    expect(value.pairedAs('camera')?.status?.timelapse).toBe(true);
    routes.controlCamera.mockRejectedValue(new Error('refused'));
    routes.listCameras.mockResolvedValue(cameras(false));
    expect(await value.control('camera', { timelapse: true })).toBe(false);
    expect(value.pairedAs('camera')?.status?.timelapse).toBe(false);
  });

  it('ignores a failed older read after a newer successful read', async () => {
    let reject!: (error: Error) => void;
    const old = new Promise<ReturnType<typeof cameras>>((_done, fail) => {
      reject = fail;
    });
    routes.listCameras.mockReturnValueOnce(old);
    const value = store();
    const pending = value.load();
    routes.listCameras.mockResolvedValue(cameras(true));
    await value.load();
    reject(new Error('old read failed'));
    await pending;
    expect(value.readFailed).toBe(false);
    expect(value.problem).toBe('');
    expect(value.pairedAs('camera')?.status?.timelapse).toBe(true);
  });
});
