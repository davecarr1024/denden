// Shows each time of a page as the clock of whoever reads it does.
"use strict";

function localize() {
  for (const time of document.querySelectorAll("time")) {
    const local = new Date(time.dateTime).toLocaleString();
    // Writing the same again would disturb what the reader has selected.
    if (time.textContent !== local) time.textContent = local;
  }
}

localize();
