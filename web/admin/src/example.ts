import type { Api, State } from './api';

export const example: State = {
  limit: 10,
  most: 50,
  shut: false,
  rooms: [
    { id: 1, owner: '', map: 'dm1', players: 3, seats: 16, bots: 0, quick: true, playing: true, locked: false },
    { id: 2, owner: 'Танкист #0A1B', map: 'dm5', players: 2, seats: 4, bots: 2, quick: false, playing: false, locked: true },
  ],
  guests: [
    { id: 11, name: 'Танкист #0A1B', address: '203.0.113.7', room: 2, ping: 38, here: 4210, away: false },
    { id: 12, name: 'Lost #00FF', address: '2001:db8:1:2::/64', room: 1, ping: 0, here: 65, away: true },
    { id: 13, name: '<b>New</b> #1234', address: '', room: 0, ping: 0, here: 3, away: false },
  ],
};

export function quietApi(state: State = example): Api {
  const nothing = () => Promise.resolve();
  return {
    look: () => Promise.resolve(structuredClone(state)),
    limitRooms: nothing,
    shut: nothing,
    announce: nothing,
    closeRoom: nothing,
    removeGuest: nothing,
  };
}
