import { createContext } from 'solid-js';

const russian = {
  'TZOD server': 'Сервер TZOD',
  'No connection with the server': 'Нет связи с сервером',
  Done: 'Готово',
  'The server did not answer': 'Сервер не ответил',
  'this number is not allowed': 'такое число нельзя',
  'the text is empty': 'текст пустой',
  'it is not here any more': 'этого здесь уже нет',
  'Number of rooms': 'Число комнат',
  Save: 'Сохранить',
  'Open rooms stay when the number is lower': 'Если уменьшить, открытые комнаты останутся',
  'Accept nobody new': 'Новых не пускать',
  'Accept new players': 'Пускать новых',
  'New players are welcome': 'Новые игроки могут заходить',
  'New players are refused, a restart lets them in again': 'Новые игроки получают отказ, перезапуск снова их пустит',
  'Message to everybody': 'Сообщение всем',
  'It is seen by those who are here now': 'Его увидят те, кто сейчас на сервере',
  Send: 'Отправить',
  Rooms: 'Комнаты',
  'There are no rooms': 'Комнат нет',
  Owner: 'Хозяин',
  Map: 'Карта',
  Players: 'Игроки',
  Bots: 'Боты',
  State: 'Состояние',
  'Quick game': 'Быстрая игра',
  'maps in turn': 'карты по очереди',
  playing: 'играют',
  waiting: 'ждут',
  password: 'пароль',
  Close: 'Закрыть',
  'Close this room and end its game?': 'Закрыть эту комнату и прервать игру?',
  'There are no players': 'Игроков нет',
  Name: 'Имя',
  Address: 'Адрес',
  'this computer': 'этот компьютер',
  Ping: 'Пинг',
  ms: 'мс',
  Room: 'Комната',
  'list of rooms': 'список комнат',
  'Time here': 'Время здесь',
  'no connection': 'нет связи',
  Remove: 'Убрать',
  'Remove this player from the server?': 'Убрать этого игрока с сервера?',
};

export type Text = keyof typeof russian;
export type Language = 'en' | 'ru';
export type Translate = (text: Text) => string;

export const Texts = createContext<Translate>((text) => text);

export function translate(language: Language, text: string): string {
  return language === 'ru' && Object.hasOwn(russian, text) ? russian[text as Text] : text;
}
