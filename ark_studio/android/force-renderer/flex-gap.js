// Chrome 83 recognizes gap in grid, so CSS.supports alone cannot detect flex spacing.
const flexProbe = document.createElement("div");
flexProbe.style.cssText = "display:flex;flex-direction:column;row-gap:1px;position:absolute;visibility:hidden";
flexProbe.append(document.createElement("div"), document.createElement("div"));
document.body.appendChild(flexProbe);
document.documentElement.classList.toggle("no-flex-gap", flexProbe.scrollHeight === 0);
flexProbe.remove();
