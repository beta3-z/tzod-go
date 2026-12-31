import type { Meta, StoryObj } from 'storybook-solidjs-vite';
import { example } from './example';
import { Guests, Rooms } from './Tables';

export default { title: 'Tables' } satisfies Meta;
type Story = StoryObj;

const nothing = () => undefined;

export const ListOfRooms: Story = { render: () => <Rooms rooms={example.rooms} onClose={nothing} /> };
export const ListOfPlayers: Story = { render: () => <Guests guests={example.guests} rooms={example.rooms} onRemove={nothing} /> };
