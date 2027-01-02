'use strict';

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

// The page holds the latest stored answer, so an equal draft has reached the server.
const draftKey = answer.form.dataset.draft;
const draft = localStorage.getItem(draftKey);
if (draft === answer.defaultValue) {
  localStorage.removeItem(draftKey);
} else if (draft !== null) {
  answer.value = draft;
}
answer.addEventListener('input', () => localStorage.setItem(draftKey, answer.value));
