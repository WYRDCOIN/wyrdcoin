import {apiRequest, sessionEvents} from './api.mjs';

const status = document.querySelector('#session-status');
const signIn = document.querySelector('#sign-in');
const retry = document.querySelector('#retry-session');
const wallet = document.querySelector('#wallet-content');
const signOut = document.querySelector('#sign-out');

function showSignedOut() {
  wallet.hidden = true;
  for (const field of wallet.querySelectorAll('[data-wallet-data]')) {
    field.replaceChildren();
  }
  retry.hidden = true;
  signIn.hidden = false;
  status.textContent = 'You are signed out.';
}

sessionEvents.addEventListener('signed-out', showSignedOut);

async function checkSession() {
  signIn.hidden = true;
  retry.hidden = true;
  wallet.hidden = true;
  status.textContent = 'Checking your session…';
  try {
    await apiRequest('/auth/me');
    wallet.hidden = false;
    status.textContent = '';
  } catch (error) {
    if (error.status === 401) return; // The API client already emitted signed-out.
    status.textContent = error.status == null || [502, 503, 504].includes(error.status)
      ? 'The wallet service is unavailable. Try again.'
      : 'Could not check your session. Try again.';
    retry.hidden = false;
  }
}

async function logout() {
  if (signOut.disabled) return;
  signOut.disabled = true;
  status.textContent = 'Signing out…';
  try {
    await apiRequest('/auth/logout', {method: 'POST'});
    showSignedOut();
  } catch (error) {
    if (error.status !== 401) {
      status.textContent = 'Could not confirm sign-out. Try again.';
    }
  } finally {
    signOut.disabled = false;
  }
}

retry.addEventListener('click', checkSession);
signOut.addEventListener('click', logout);
window.addEventListener('pageshow', event => {
  if (event.persisted) checkSession();
});
checkSession();
