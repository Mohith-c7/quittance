import { createContext, useContext, useEffect, useEffectEvent } from "react";

export interface PageCommand {
  label: string;
  run: () => void;
}

/** What the page that is open offers to the command palette, the newest last. */
export class PageCommands {
  private readonly commands: PageCommand[] = [];

  add(command: PageCommand): () => void {
    this.commands.push(command);
    return () => {
      this.commands.splice(this.commands.indexOf(command), 1);
    };
  }

  list(): readonly PageCommand[] {
    return [...this.commands];
  }
}

export const CurrentPageCommands = createContext<PageCommands>(new PageCommands());

/** Offers a button of the page in the palette while the button is shown. It opens a form and never writes. */
export function usePageCommand(label: string, run: () => void): void {
  const commands = useContext(CurrentPageCommands);
  const onRun = useEffectEvent(run);
  useEffect(
    () =>
      commands.add({
        label,
        run: () => {
          onRun();
        },
      }),
    [commands, label],
  );
}
