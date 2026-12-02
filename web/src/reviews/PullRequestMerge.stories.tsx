import type { Meta, StoryObj } from "@storybook/react-vite";
import { PullRequestMerge } from "./PullRequestMerge";

// Merging a pull request of yours from ws: one that's ready, a stack whole,
// one only waiting (left to merge by itself once it can), one that's been
// left to, one that can't be merged from where it's shown, and one being
// asked; and, where its base has a merge queue, one ready to add to it and
// one that's in it.

const meta: Meta<typeof PullRequestMerge> = { title: "Reviews/PullRequestMerge", component: PullRequestMerge, args: { onMerge: () => {}, onStop: () => {} } };
export default meta;

type Story = StoryObj<typeof PullRequestMerge>;

export const Ready: Story = { args: { offer: "now", primary: true } };
export const Stack: Story = { args: { offer: "now", stack: true, primary: true } };
export const Waiting: Story = { args: { offer: "ready" } };
export const MergesWhenReady: Story = { args: { offer: "on" } };
export const NotHere: Story = { args: { offer: "now", unavailable: "Capsule is not at #46's commit on GitHub: what would merge is not what is shown here" } };
export const Merging: Story = { args: { offer: "now", primary: true, busy: true } };
export const QueueReady: Story = { args: { offer: "now", queue: true, primary: true } };
export const InQueue: Story = { args: { offer: "queued", queue: true } };
