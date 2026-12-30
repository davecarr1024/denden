// What every page does: it shows each time as the clock of whoever reads it does. It comes
// after live.js, which first keeps the page as the server wrote it, to compare later
// readings with.
"use strict";

function localize() {
  for (const time of document.querySelectorAll("time")) {
    const local = new Date(time.dateTime).toLocaleString();
    // Writing the same again would disturb what the reader has selected.
    if (time.textContent !== local) time.textContent = local;
  }
}

localize();
