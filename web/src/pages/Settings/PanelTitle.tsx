// A settings panel's title. In Settings' own tabs it is a second-level heading under the page's
// title; opened from its own Manage entry (Epic 11 story 11.15) the panel is the page, and
// its title is the page's, with the "?" beside it.
import { createContext, useContext, type ReactNode } from "react";
import { TitleRow } from "../../help/HelpLink";

export const OwnPage = createContext(false);

export function PanelTitle({ id, children }: { id?: string; children: ReactNode }) {
  return useContext(OwnPage) ? (
    <TitleRow>
      <h1 id={id}>{children}</h1>
    </TitleRow>
  ) : (
    <h2 id={id}>{children}</h2>
  );
}
