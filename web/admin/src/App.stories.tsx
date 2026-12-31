import type { Meta, StoryObj } from 'storybook-solidjs-vite';
import { App } from './App';
import { example, quietApi } from './example';

const meta = { component: App, args: { api: quietApi() } } satisfies Meta<typeof App>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Busy: Story = {};
export const Empty: Story = { args: { api: quietApi({ ...example, rooms: [], guests: [] }) } };
export const Shut: Story = { args: { api: quietApi({ ...example, shut: true }) } };
export const NoConnection: Story = { args: { api: { ...quietApi(), look: () => Promise.reject(new Error('no connection')) } } };
