// Home as the message center (home-center.js): the messages move from
// Execute › Board to Home, the Board keeps the task columns as Execute's
// second sub-tab (Runs first).  One switch, easy to revert: HOME_IS_BOARD
// below, or per browser localStorage["ark.flag.homeBoard"] = "0" / "1" to
// compare both.

const HOME_IS_BOARD = true;
const KEY = "ark.flag.homeBoard";

/** Whether Home is the message center (and Execute opens Runs first). */
export function homeIsBoard() {
  try {
    const v = localStorage.getItem(KEY);
    if (v === "0") return false;
    if (v === "1") return true;
  } catch { /* storage unavailable */ }
  return HOME_IS_BOARD;
}
