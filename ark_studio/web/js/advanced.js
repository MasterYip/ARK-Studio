// All features are always shown: the former "Show advanced features" switch
// (which hid Distribution, the design-system panel, Import and InfoHub
// entries) is gone.  Callers keep asking advancedEnabled(); it is always true.

export const ADVANCED_CHANGED = "ark:advanced-changed";

export function advancedEnabled() {
  return true;
}
