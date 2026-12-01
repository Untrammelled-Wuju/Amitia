import { readonly, ref, shallowReadonly, shallowRef } from "vue";

const storageKey = "amitia.chat.send-on-enter.desktop.v1";
const preferenceError = shallowRef<unknown>(null);
function load() {
  try {
    const value = localStorage.getItem(storageKey) !== "false";
    preferenceError.value = null;
    return value;
  }
  catch (error) {
    preferenceError.value = error;
    return true;
  }
}
const sendOnEnter = ref(load());

export function useChatInputPreference() {
  function setSendOnEnter(value: boolean) {
    if (preferenceError.value != null) throw preferenceError.value;
    try {
      localStorage.setItem(storageKey, String(value));
      sendOnEnter.value = value;
    } catch (error) {
      preferenceError.value = error;
      throw error;
    }
  }
  function reloadPreference() {
    const value = load();
    if (preferenceError.value == null) sendOnEnter.value = value;
  }
  return { sendOnEnter: readonly(sendOnEnter), preferenceError: shallowReadonly(preferenceError), setSendOnEnter, reloadPreference };
}

export function shouldEnterSend(event: KeyboardEvent, enabled: boolean) {
  return enabled && event.key === "Enter" && !event.shiftKey && !event.ctrlKey
    && !event.altKey && !event.metaKey && !event.isComposing && event.keyCode !== 229 && !event.repeat;
}
