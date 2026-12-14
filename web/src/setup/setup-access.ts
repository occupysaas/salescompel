// Whether the session may use Setup (today: manage validation rules, which needs Modify All Data).
// The web session has no permission list yet, so this asks the rules endpoint once per session:
// success shows Setup; 403 or any other failure hides it until the next app load or session.
// A future permissions endpoint can replace checkSetupAccess without touching its callers.
import { shallowRef } from 'vue';
import { api } from '../api.ts';
import { onSessionEnded } from '../session.ts';

type Request = (path: string) => Promise<unknown>;
export const setupAllowed = shallowRef(false);
let pending: Promise<boolean> | undefined;
let generation = 0;
onSessionEnded(() => { generation++; pending = undefined; setupAllowed.value = false; });

export function checkSetupAccess(request: Request = api): Promise<boolean> {
  if (!pending) {
    const current = generation;
    pending = request('candidate/validationRules?object=Account').then(() => true, () => false).then(allowed => {
      if (current === generation) setupAllowed.value = allowed;
      return allowed;
    });
  }
  return pending;
}
/** For tests: forget the cached answer. */
export function resetSetupAccess(): void { generation++; pending = undefined; setupAllowed.value = false; }
