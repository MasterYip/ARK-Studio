// Home as the message center (home-center.js): the messages move from
// Execute › Board to Home, the Board keeps the task columns as Execute's
// second sub-tab (Runs first).  One switch, easy to revert: HOME_IS_BOARD
// below.

const HOME_IS_BOARD = true;

/** Whether Home is the message center (and Execute opens Runs first). */
export function homeIsBoard() {
  return HOME_IS_BOARD;
}
