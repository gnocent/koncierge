import './app.css';
import { mount } from 'svelte';
import App from './App.svelte';
import './lib/fonts.svelte';
import './lib/frame.svelte';
import './lib/keys';

const app = mount(App, { target: document.getElementById('app')! });

export default app;
