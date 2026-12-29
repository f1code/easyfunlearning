'use strict';

// app.js calls this too.
function typeset(root) {
  for (const el of root.querySelectorAll('.math')) {
    katex.render(el.textContent, el, { displayMode: el.classList.contains('display'), throwOnError: false });
  }
}

typeset(document);
