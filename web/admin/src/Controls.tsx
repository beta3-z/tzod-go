import { createMemo, createSignal, useContext } from 'solid-js';
import { Texts } from './texts';

export const longestAnnouncement = 90;

export function RoomLimit(props: { limit: number; most: number; onSave: (rooms: number) => void }) {
  const t = useContext(Texts);
  const saved = createMemo(() => props.limit);
  const [rooms, setRooms] = createSignal(() => saved());
  return (
    <form
      class="panel"
      onSubmit={(e) => {
        e.preventDefault();
        props.onSave(rooms());
      }}
    >
      <label for="rooms">{t('Number of rooms')}</label>
      <div class="line">
        <input
          id="rooms"
          type="number"
          required
          min="0"
          max={props.most}
          value={rooms()}
          onInput={(e) => setRooms(e.currentTarget.valueAsNumber)}
        />
        <button type="submit" disabled={rooms() === saved()}>
          {t('Save')}
        </button>
      </div>
      <small>{t('Open rooms stay when the number is lower')}</small>
    </form>
  );
}

export function Door(props: { shut: boolean; onShut: (shut: boolean) => void }) {
  const t = useContext(Texts);
  return (
    <section class={['panel', { warning: props.shut }]}>
      <span>
        {t(props.shut ? 'New players are refused, a restart lets them in again' : 'New players are welcome')}
      </span>
      <button type="button" onClick={() => { props.onShut(!props.shut); }}>
        {t(props.shut ? 'Accept new players' : 'Accept nobody new')}
      </button>
    </section>
  );
}

export function Announcement(props: { onSend: (text: string) => Promise<boolean> }) {
  const t = useContext(Texts);
  const [text, setText] = createSignal('');
  const send = async () => {
    const sent = text();
    if (await props.onSend(sent)) setText((now) => (now === sent ? '' : now));
  };
  return (
    <form
      class="panel"
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      <label for="announcement">{t('Message to everybody')}</label>
      <div class="line">
        <input
          id="announcement"
          type="text"
          required
          autocomplete="off"
          maxlength={longestAnnouncement}
          value={text()}
          onInput={(e) => setText(e.currentTarget.value)}
        />
        <button type="submit" disabled={text().trim() === ''}>
          {t('Send')}
        </button>
      </div>
      <small>{t('It is seen by those who are here now')}</small>
    </form>
  );
}
