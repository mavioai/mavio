// Stories of the subtitle style's settings (subtitle-style.tsx): the
// system's style, and a preset's, kept by this browser, as no server is
// signed in to.
import { DeviceKind } from "@mavio/proto/mavio/user/v1/user_pb";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { type ReactNode, useLayoutEffect } from "react";

import { setPrefs, usePrefs } from "../prefs.ts";
import { defaultLook, type Look, withPreset } from "../subtitle-appearance.ts";
import { SubtitleStyleGroups } from "./subtitle-style.tsx";

const meta: Meta = { title: "Screens/Subtitle Style" };
export default meta;

type Story = StoryObj;

/** Keeps look as this browser's style, drawing the story once it holds. */
function Kept({ look, children }: { look: Look; children: ReactNode }) {
  const { subtitleLook } = usePrefs();
  useLayoutEffect(() => setPrefs({ subtitleLook: look }), [look]);
  return subtitleLook ? <div className="mx-auto max-w-2xl p-6">{children}</div> : null;
}

export const System: Story = {
  render: () => (
    <Kept look={defaultLook(DeviceKind.COMPUTER)}>
      <SubtitleStyleGroups />
    </Kept>
  ),
};

export const HighContrast: Story = {
  render: () => (
    <Kept look={withPreset(defaultLook(DeviceKind.COMPUTER), "highContrast")}>
      <SubtitleStyleGroups />
    </Kept>
  ),
};

export const Boxed: Story = {
  render: () => (
    <Kept look={withPreset(defaultLook(DeviceKind.COMPUTER), "boxed")}>
      <SubtitleStyleGroups />
    </Kept>
  ),
};
