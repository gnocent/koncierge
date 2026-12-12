/** Whether a menu of an object is open: the Escape that closes it is the menu's, the screen under it keeps its own. */
export const menuOuvert = (): boolean => !!document.querySelector('[role="menu"]:popover-open');
