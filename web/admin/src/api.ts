export interface Room {
  id: number;
  owner: string;
  map: string;
  players: number;
  seats: number;
  bots: number;
  quick: boolean;
  playing: boolean;
  locked: boolean;
}

export interface Guest {
  id: number;
  name: string;
  address: string;
  room: number;
  ping: number;
  here: number;
  away: boolean;
}

export interface State {
  limit: number;
  most: number;
  shut: boolean;
  rooms: Room[];
  guests: Guest[];
}

export interface Api {
  look(): Promise<State>;
  limitRooms(rooms: number): Promise<void>;
  shut(shut: boolean): Promise<void>;
  announce(text: string): Promise<void>;
  closeRoom(id: number): Promise<void>;
  removeGuest(id: number): Promise<void>;
}

const patience = 5000;

async function ask(path: string, init: RequestInit): Promise<Response> {
  const answer = await fetch(`api/${path}`, { ...init, signal: AbortSignal.timeout(patience) });
  if (!answer.ok) throw new Error((await answer.text()).trim());
  return answer;
}

async function act(path: string, body: object = {}): Promise<void> {
  await ask(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
}

export const server: Api = {
  look: async () => (await (await ask('state', {})).json()) as State,
  limitRooms: (rooms) => act('limit', { rooms }),
  shut: (shut) => act('shut', { shut }),
  announce: (text) => act('announce', { text }),
  closeRoom: (id) => act(`rooms/${String(id)}/close`),
  removeGuest: (id) => act(`guests/${String(id)}/remove`),
};
