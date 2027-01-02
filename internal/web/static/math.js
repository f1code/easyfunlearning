'use strict';

// MathLive editors write multi-line formulas with \displaylines, which KaTeX lacks.
const macros = { '\\displaylines': '\\begin{gathered}#1\\end{gathered}' };

// preview.js calls this too.
function typeset(root) {
  for (const el of root.querySelectorAll('.math')) {
    katex.render(el.textContent, el, { displayMode: el.classList.contains('display'), throwOnError: false, macros });
  }
}

typeset(document);
