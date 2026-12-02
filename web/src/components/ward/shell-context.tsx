import { createContext, useContext } from "react";

export type SettingsPage = "appearance" | "connection" | "shortcuts" | "about";

export interface Shell {
  openPalette: () => void;
  openSettings: (page?: SettingsPage) => void;
}

export const ShellContext = createContext<Shell>({ openPalette: () => {}, openSettings: () => {} });

export function useShell() {
  return useContext(ShellContext);
}
