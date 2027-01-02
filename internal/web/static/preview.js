'use strict';

const preview = document.getElementById('preview');
const toggle = document.getElementById('toggle');
const text = toggle.form.querySelector('textarea');

// A flag, since disabling the button could drop its keyboard focus.
let loading = false;
toggle.addEventListener('click', async () => {
  if (loading) return;
  if (text.hidden) {
    preview.hidden = true;
    text.hidden = false;
    toggle.textContent = 'Preview';
    return;
  }
  loading = true;
  try {
    const res = await fetch('/preview', {
      method: 'POST', headers: { 'Content-Type': 'text/plain' }, body: text.value,
    });
    if (!res.ok) throw new Error(res.status);
    preview.innerHTML = await res.text();
    typeset(preview);
  } catch {
    preview.textContent = 'The preview failed. Your text is safe: press Edit.';
  }
  loading = false;
  text.hidden = true;
  preview.hidden = false;
  toggle.textContent = 'Edit';
});
