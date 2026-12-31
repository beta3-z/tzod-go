import { render } from '@solidjs/web';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import type { Api, State } from './api';
import { App } from './App';
import { example, quietApi } from './example';

let state: State;
let api: Api;
let at: HTMLElement;
let dispose: () => void;

const settle = () => vi.advanceTimersByTimeAsync(0);
const poll = () => vi.advanceTimersByTimeAsync(2000);

async function open() {
  dispose = render(() => <App api={api} />, at);
  await settle();
}

function button(text: string, index = 0): HTMLButtonElement {
  const found = [...at.querySelectorAll('button')].filter((b) => b.textContent === text)[index];
  if (!found) throw new Error(`no button ${text}`);
  return found;
}

function input(id: string): HTMLInputElement {
  const found = at.querySelector<HTMLInputElement>(`#${id}`);
  if (!found) throw new Error(`no input ${id}`);
  return found;
}

function type(id: string, text: string) {
  input(id).value = text;
  input(id).dispatchEvent(new InputEvent('input', { bubbles: true }));
}

const status = () => at.querySelector('[role=status]')?.textContent;

beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
  state = structuredClone(example);
  api = { ...quietApi(), look: () => Promise.resolve(structuredClone(state)) };
  at = document.createElement('main');
  document.body.append(at);
});

afterEach(() => {
  dispose();
  at.remove();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test('names of players are only text', async () => {
  await open();
  expect(at.querySelector('td b')).toBeNull();
  expect(at.textContent).toContain('<b>New</b> #1234');
});

test('the page updates itself every two seconds', async () => {
  await open();
  expect(at.textContent).toContain('Players: 3');
  state.guests.pop();
  await vi.advanceTimersByTimeAsync(1900);
  expect(at.textContent).toContain('Players: 3');
  await vi.advanceTimersByTimeAsync(200);
  expect(at.textContent).toContain('Players: 2');
});

test('a closed page asks for nothing', async () => {
  const look = vi.spyOn(api, 'look');
  await open();
  dispose();
  await poll();
  expect(look).toHaveBeenCalledTimes(1);
});

test('an update keeps what is typed', async () => {
  await open();
  type('rooms', '7');
  type('announcement', 'Restart');
  await poll();
  expect(input('rooms').value).toBe('7');
  expect(input('announcement').value).toBe('Restart');
  state.limit = 12;
  await poll();
  expect(input('rooms').value).toBe('12');
});

test('the number of rooms is saved', async () => {
  const save = vi.spyOn(api, 'limitRooms');
  await open();
  expect(button('Save').disabled).toBe(true);
  type('rooms', '7');
  await settle();
  button('Save').click();
  await settle();
  expect(save.mock.calls).toEqual([[7]]);
  expect(status()).toBe('Done');
});

test('a room is closed only after a question', async () => {
  const close = vi.spyOn(api, 'closeRoom');
  const question = vi.spyOn(window, 'confirm').mockReturnValue(false);
  await open();
  button('Close', 1).click();
  await settle();
  expect(close).not.toHaveBeenCalled();
  question.mockReturnValue(true);
  button('Close', 1).click();
  await settle();
  expect(close.mock.calls).toEqual([[2]]);
});

test('a player is removed only after a question with the name', async () => {
  const remove = vi.spyOn(api, 'removeGuest');
  const question = vi.spyOn(window, 'confirm').mockReturnValue(false);
  await open();
  button('Remove').click();
  await settle();
  expect(remove).not.toHaveBeenCalled();
  expect(question.mock.calls[0]?.[0]).toContain('Танкист #0A1B');
  question.mockReturnValue(true);
  button('Remove').click();
  await settle();
  expect(remove.mock.calls).toEqual([[11]]);
});

test('new players are refused and accepted again', async () => {
  const shut = vi.spyOn(api, 'shut').mockImplementation((on) => {
    state.shut = on;
    return Promise.resolve();
  });
  await open();
  button('Accept nobody new').click();
  await settle();
  button('Accept new players').click();
  await settle();
  expect(shut.mock.calls).toEqual([[true], [false]]);
});

test('a message stays in the field until it is sent', async () => {
  const announce = vi.spyOn(api, 'announce').mockRejectedValueOnce(new Error('the text is empty'));
  await open();
  expect(button('Send').disabled).toBe(true);
  type('announcement', 'Restart');
  await settle();
  button('Send').click();
  await settle();
  expect(status()).toBe('the text is empty');
  expect(input('announcement').value).toBe('Restart');
  button('Send').click();
  await settle();
  expect(input('announcement').value).toBe('');
  expect(announce.mock.calls).toEqual([['Restart'], ['Restart']]);
});

test('a lost server is noticed and found again', async () => {
  await open();
  const look = vi.spyOn(api, 'look').mockRejectedValue(new TypeError('failed'));
  await poll();
  expect(status()).toBe('No connection with the server');
  expect(at.textContent).toContain('Players: 3');
  look.mockResolvedValue(state);
  await poll();
  expect(status()).toBe('');
});

test('an old answer does not replace a new one', async () => {
  await open();
  let late: (s: State) => void = () => undefined;
  vi.spyOn(api, 'look').mockImplementationOnce(() => new Promise((resolve) => (late = resolve)));
  await poll();
  state.shut = true;
  button('Accept nobody new').click();
  await settle();
  late(example);
  await settle();
  expect(button('Accept new players')).toBeTruthy();
});

test('an old answer does not change the news about the connection', async () => {
  await open();
  const late: { resolve: (s: State) => void; reject: (e: Error) => void }[] = [];
  const look = vi.spyOn(api, 'look');
  const hang = () => look.mockImplementationOnce(() => new Promise((resolve, reject) => late.push({ resolve, reject })));
  hang();
  await poll();
  button('Accept nobody new').click();
  await settle();
  late[0]?.reject(new Error('timeout'));
  await settle();
  expect(status()).toBe('Done');
  hang();
  await poll();
  look.mockRejectedValueOnce(new Error('timeout'));
  button('Accept nobody new').click();
  await settle();
  expect(status()).toBe('No connection with the server');
  late[1]?.resolve(example);
  await settle();
  expect(status()).toBe('No connection with the server');
});

test('quick games differ in both tables', async () => {
  const question = vi.spyOn(window, 'confirm').mockReturnValue(false);
  state.rooms = [0x10001, 0x20001].map((id) => ({ ...example.rooms[0], id }) as State['rooms'][number]);
  state.guests = state.guests.slice(0, 1).map((guest) => ({ ...guest, room: 0x20001 }));
  await open();
  const rows = [...at.querySelectorAll('tbody tr')].map((row) => row.textContent);
  expect(rows[0]).toContain('Quick game 00010001');
  expect(rows[1]).toContain('Quick game 00020001');
  expect(rows[2]).toContain('Quick game 00020001');
  button('Close', 1).click();
  expect(question.mock.calls[0]?.[0]).toContain('Quick game 00020001');
});

test('the language is remembered', async () => {
  await open();
  button('Русский').click();
  await settle();
  expect(at.textContent).toContain('Игроки: 3');
  dispose();
  document.documentElement.lang = '';
  await open();
  expect(at.textContent).toContain('Игроки: 3');
  expect(document.documentElement.lang).toBe('ru');
});
