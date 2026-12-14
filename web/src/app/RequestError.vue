<script setup lang="ts">
import { t } from '../i18n';
import { limitMessage } from '../records/errors.ts';
// The text of a failed request: a refusal for volume in words, else the general message and the code.
// "bare" leaves the general message out, where the code is a message of its own.
defineProps<{ code: string; bare?: boolean }>();
</script>
<template><template v-if="limitMessage(code)">{{ t(limitMessage(code)!.key, limitMessage(code)!.values) }}</template><template v-else><template v-if="!bare">{{ t('state.error') }}{{ ' ' }}</template><bdi :dir="bare ? undefined : 'ltr'">{{ code }}</bdi></template></template>
