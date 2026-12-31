import { For, Show, useContext } from 'solid-js';
import type { Guest, Room } from './api';
import { Texts, type Translate } from './texts';
import { duration } from './time';

function titleOf(room: Room, t: Translate): string {
  return room.quick ? `${t('Quick game')} ${room.id.toString(16).toUpperCase().padStart(8, '0')}` : room.owner;
}

export function Rooms(props: { rooms: Room[]; onClose: (id: number) => void }) {
  const t = useContext(Texts);
  return (
    <section>
      <h2>
        {t('Rooms')}: {props.rooms.length}
      </h2>
      <Show when={props.rooms.length > 0} fallback={<p>{t('There are no rooms')}</p>}>
        <table>
          <thead>
            <tr>
              <th>{t('Owner')}</th>
              <th>{t('Map')}</th>
              <th>{t('Players')}</th>
              <th>{t('Bots')}</th>
              <th>{t('State')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            <For each={props.rooms} keyed={(room) => room.id}>
              {(room) => (
                <tr>
                  <td>{titleOf(room(), t)}</td>
                  <td>{room().quick ? t('maps in turn') : room().map}</td>
                  <td>
                    {room().players} / {room().seats}
                  </td>
                  <td>{room().quick ? '–' : room().bots}</td>
                  <td>
                    {t(room().playing ? 'playing' : 'waiting')}
                    <Show when={room().locked}>, {t('password')}</Show>
                  </td>
                  <td>
                    <button
                      type="button"
                      class="danger"
                      onClick={() => {
                        if (confirm(`${t('Close this room and end its game?')}\n${titleOf(room(), t)}`)) props.onClose(room().id);
                      }}
                    >
                      {t('Close')}
                    </button>
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </Show>
    </section>
  );
}

export function Guests(props: { guests: Guest[]; rooms: Room[]; onRemove: (id: number) => void }) {
  const t = useContext(Texts);
  const place = (guest: Guest) => {
    const room = props.rooms.find((r) => r.id === guest.room);
    return room ? titleOf(room, t) : t('list of rooms');
  };
  const ping = (guest: Guest) => {
    if (guest.away) return t('no connection');
    return guest.ping > 0 ? `${String(guest.ping)} ${t('ms')}` : '–';
  };
  return (
    <section>
      <h2>
        {t('Players')}: {props.guests.length}
      </h2>
      <Show when={props.guests.length > 0} fallback={<p>{t('There are no players')}</p>}>
        <table>
          <thead>
            <tr>
              <th>{t('Name')}</th>
              <th>{t('Address')}</th>
              <th>{t('Ping')}</th>
              <th>{t('Room')}</th>
              <th>{t('Time here')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            <For each={props.guests} keyed={(guest) => guest.id}>
              {(guest) => (
                <tr class={{ away: guest().away }}>
                  <td>{guest().name}</td>
                  <td>{guest().address || t('this computer')}</td>
                  <td>{ping(guest())}</td>
                  <td>{place(guest())}</td>
                  <td>{duration(guest().here)}</td>
                  <td>
                    <button
                      type="button"
                      class="danger"
                      onClick={() => {
                        if (confirm(`${t('Remove this player from the server?')}\n${guest().name}`)) props.onRemove(guest().id);
                      }}
                    >
                      {t('Remove')}
                    </button>
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </Show>
    </section>
  );
}
