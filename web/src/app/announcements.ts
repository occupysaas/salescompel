import { nextTick, ref } from 'vue';
export const actionAnnouncement = ref('');
export async function announceAction(key: string): Promise<void> {
  actionAnnouncement.value = '';
  await nextTick();
  actionAnnouncement.value = key;
}
