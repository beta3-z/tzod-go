import { createEffect, createSignal, onSettled, Show } from 'solid-js';
import type { Api, State } from './api';
import { Announcement, Door, RoomLimit } from './Controls';
import { Guests, Rooms } from './Tables';
import { translate, Texts, type Language, type Text } from './texts';

const pause = 2000;
const languageKey = 'language';

export function App(props: { api: Api }) {
  const [language, setLanguage] = createSignal<Language>(localStorage.getItem(languageKey) === 'ru' ? 'ru' : 'en');
  const [state, setState] = createSignal<State | null>(null);
  const [lost, setLost] = createSignal(false);
  const [result, setResult] = createSignal<{ text: string; failed: boolean } | null>(null);
  const t = (text: Text) => translate(language(), text);
  let asked = 0;
  let shown = 0;

  const look = async () => {
    const turn = ++asked;
    const now = await props.api.look().catch(() => null);
    if (turn < shown) return;
    shown = turn;
    setLost(now === null);
    if (now) setState(now);
  };

  const act = async (action: Promise<void>) => {
    let done = true;
    try {
      await action;
      setResult({ text: 'Done', failed: false });
    } catch (error) {
      done = false;
      setResult({ text: error instanceof Error && error.name === 'Error' ? error.message : 'The server did not answer', failed: true });
    }
    await look();
    return done;
  };

  onSettled(() => {
    let timer = 0;
    let gone = false;
    const again = async () => {
      await look();
      if (!gone) timer = window.setTimeout(() => void again(), pause);
    };
    void again();
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  });

  createEffect(language, (now) => {
    document.documentElement.lang = now;
  });

  const choose = (next: Language) => {
    localStorage.setItem(languageKey, next);
    setLanguage(next);
  };

  return (
    <Texts value={t}>
      <header>
        <h1>{t('TZOD server')}</h1>
        <button type="button" lang={language() === 'en' ? 'ru' : 'en'} onClick={() => { choose(language() === 'en' ? 'ru' : 'en'); }}>
          {language() === 'en' ? 'Русский' : 'English'}
        </button>
      </header>
      <p class={['result', { failed: lost() || result()?.failed === true }]} role="status">
        {lost() ? t('No connection with the server') : translate(language(), result()?.text ?? '')}
      </p>
      <Show when={state()}>
        {(now) => (
          <>
            <div class="controls">
              <RoomLimit limit={now().limit} most={now().most} onSave={(rooms) => void act(props.api.limitRooms(rooms))} />
              <Door shut={now().shut} onShut={(shut) => void act(props.api.shut(shut))} />
              <Announcement onSend={(text) => act(props.api.announce(text))} />
            </div>
            <Rooms rooms={now().rooms} onClose={(id) => void act(props.api.closeRoom(id))} />
            <Guests guests={now().guests} rooms={now().rooms} onRemove={(id) => void act(props.api.removeGuest(id))} />
          </>
        )}
      </Show>
    </Texts>
  );
}
