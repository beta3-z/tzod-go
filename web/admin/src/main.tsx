import { render } from '@solidjs/web';
import { server } from './api';
import { App } from './App';
import './style.css';

const root = document.getElementById('root');
if (root) render(() => <App api={server} />, root);
