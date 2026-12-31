import { afterEach, expect, test, vi } from 'vitest';
import { server } from './api';
import { duration } from './time';

const answer = vi.fn<typeof fetch>();
vi.stubGlobal('fetch', answer);
afterEach(() => answer.mockReset());

test('requests are relative to the secret path', async () => {
  answer.mockImplementation(() => Promise.resolve(new Response('{"limit":1}')));
  expect(await server.look()).toEqual({ limit: 1 });
  await server.closeRoom(7);
  await server.removeGuest(8);
  await server.limitRooms(9);
  const calls = answer.mock.calls.map(([url, init]) => [url, init?.method, init?.body]);
  expect(calls).toEqual([
    ['api/state', undefined, undefined],
    ['api/rooms/7/close', 'POST', '{}'],
    ['api/guests/8/remove', 'POST', '{}'],
    ['api/limit', 'POST', '{"rooms":9}'],
  ]);
});

test('a refusal tells its reason', async () => {
  answer.mockResolvedValue(new Response('it is not here any more\n', { status: 404 }));
  await expect(server.closeRoom(7)).rejects.toThrow(/^it is not here any more$/);
});

test('time is readable', () => {
  expect([0, 65, 3600, 90061].map(duration)).toEqual(['0:00:00', '0:01:05', '1:00:00', '25:01:01']);
});
