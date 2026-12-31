import type { Meta, StoryObj } from 'storybook-solidjs-vite';
import { Announcement, Door, RoomLimit } from './Controls';

export default { title: 'Controls' } satisfies Meta;
type Story = StoryObj;

const nothing = () => undefined;

export const NumberOfRooms: Story = { render: () => <RoomLimit limit={10} most={50} onSave={nothing} /> };
export const OpenDoor: Story = { render: () => <Door shut={false} onShut={nothing} /> };
export const ShutDoor: Story = { render: () => <Door shut onShut={nothing} /> };
export const Message: Story = { render: () => <Announcement onSend={() => Promise.resolve(true)} /> };
