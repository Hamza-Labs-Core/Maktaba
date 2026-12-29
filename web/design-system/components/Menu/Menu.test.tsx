import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Menu } from "./Menu";

describe("Menu", () => {
  it("opens, exposes role=menu, selects an item and closes", async () => {
    const onSelect = vi.fn();
    render(
      <Menu
        trigger="Actions"
        items={[
          { id: "edit", label: "Edit", onSelect },
          { id: "del", label: "Delete", onSelect: () => {} },
        ]}
      />
    );
    const user = userEvent.setup();
    const trigger = screen.getByRole("button", { name: "Actions" });
    expect(trigger).toHaveAttribute("aria-haspopup", "menu");
    await user.click(trigger);
    expect(screen.getByRole("menu")).toBeInTheDocument();
    await user.click(screen.getByRole("menuitem", { name: "Edit" }));
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("closes on Escape and restores focus to the trigger", async () => {
    render(<Menu trigger="Actions" items={[{ id: "a", label: "A", onSelect: () => {} }]} />);
    const user = userEvent.setup();
    const trigger = screen.getByRole("button", { name: "Actions" });
    await user.click(trigger);
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  // Story 11.15: what the account menu needs of it
  const account = (onSelect = vi.fn()) => (
    <Menu
      trigger={<span aria-hidden="true">N</span>}
      triggerLabel="Account menu"
      header="Signed in as nur"
      items={[
        { id: "account", label: "Account", href: "/account", onSelect, current: true },
        { id: "off", label: "Off", onSelect, disabled: true },
        {
          id: "theme",
          label: "Theme",
          meta: "Dark",
          onSelect,
          keepOpen: true,
          separatorBefore: true,
        },
        { id: "tokens", label: "Tokens", onSelect },
      ]}
    />
  );
  const item = (name: string) => screen.getByRole("menuitem", { name });

  it("names a trigger that has no words, and shows the header outside the menu's items", async () => {
    render(account());
    await userEvent.click(screen.getByRole("button", { name: "Account menu" }));
    expect(screen.getByRole("menu", { name: "Account menu" })).not.toHaveTextContent("Signed in");
    expect(screen.getByText("Signed in as nur")).toBeInTheDocument();
    expect(screen.getAllByRole("separator")).toHaveLength(1);
  });

  it("an item with href is a link: a plain click selects, a modified one is the browser's", async () => {
    const onSelect = vi.fn();
    render(account(onSelect));
    await userEvent.click(screen.getByRole("button"));
    expect(item("Account")).toHaveAttribute("href", "/account");
    expect(item("Account")).toHaveAttribute("aria-current", "page");
    fireEvent.click(item("Account"), { metaKey: true });
    expect(onSelect).not.toHaveBeenCalled();
    expect(fireEvent.click(item("Account"))).toBe(false); // the browser does not follow it too
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("Space follows a link, as it presses a button", async () => {
    const onSelect = vi.fn();
    render(account(onSelect));
    screen.getByRole("button").focus();
    await userEvent.keyboard("{Enter} ");
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  it("keepOpen changes a setting in place, with its value in the item's name", async () => {
    const onSelect = vi.fn();
    render(account(onSelect));
    await userEvent.click(screen.getByRole("button"));
    await userEvent.click(item("Theme Dark"));
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("menu")).toBeInTheDocument();
  });

  it("the arrows skip a disabled item and wrap; a letter goes to the next one that starts with it", async () => {
    render(account());
    screen.getByRole("button").focus();
    await userEvent.keyboard("{ArrowUp}");
    expect(item("Tokens")).toHaveFocus();
    await userEvent.keyboard("{ArrowDown}");
    expect(item("Account")).toHaveFocus();
    await userEvent.keyboard("{ArrowDown}");
    expect(item("Theme Dark")).toHaveFocus();
    await userEvent.keyboard("t");
    expect(item("Tokens")).toHaveFocus();
    await userEvent.keyboard("T");
    expect(item("Theme Dark")).toHaveFocus();
    await userEvent.keyboard("o"); // disabled: stays
    expect(item("Theme Dark")).toHaveFocus();
  });

  it("closes on a press outside, also when the page stops the event", async () => {
    render(
      <>
        {account()}
        <p onMouseDown={(e) => e.stopPropagation()}>outside</p>
      </>
    );
    await userEvent.click(screen.getByRole("button"));
    fireEvent.mouseDown(screen.getByText("outside"));
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });
});
