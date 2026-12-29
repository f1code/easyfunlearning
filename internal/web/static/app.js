'use strict';

function typeset(root) {
  for (const el of root.querySelectorAll('.math')) {
    katex.render(el.textContent, el, { displayMode: el.classList.contains('display'), throwOnError: false });
  }
}

const copy = document.getElementById('copy');
const copyLabel = copy.textContent;
copy.addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(copy.dataset.markdown);
    copy.textContent = 'Copied';
  } catch {
    copy.textContent = 'Copying failed';
  }
  setTimeout(() => { copy.textContent = copyLabel; }, 1500);
});

const answer = document.getElementById('answer');
const preview = document.getElementById('preview');
const toggle = document.getElementById('toggle');

// The page holds the latest stored answer, so an equal draft has reached the server.
const draftKey = answer.form.dataset.draft;
const draft = localStorage.getItem(draftKey);
if (draft === answer.defaultValue) {
  localStorage.removeItem(draftKey);
} else if (draft !== null) {
  answer.value = draft;
}
answer.addEventListener('input', () => localStorage.setItem(draftKey, answer.value));

// A flag, since disabling the button could drop its keyboard focus.
let loading = false;
toggle.addEventListener('click', async () => {
  if (loading) return;
  if (answer.hidden) {
    preview.hidden = true;
    answer.hidden = false;
    toggle.textContent = 'Preview';
    return;
  }
  loading = true;
  try {
    const res = await fetch('/preview', {
      method: 'POST', headers: { 'Content-Type': 'text/plain' }, body: answer.value,
    });
    if (!res.ok) throw new Error(res.status);
    preview.innerHTML = await res.text();
    typeset(preview);
  } catch {
    preview.textContent = 'The preview failed. Your text is safe: press Edit.';
  }
  loading = false;
  answer.hidden = true;
  preview.hidden = false;
  toggle.textContent = 'Edit';
});

// Last, so that drafts work even if KaTeX didn't load.
typeset(document);
