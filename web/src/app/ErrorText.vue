<script setup lang="ts">
import { t } from '../i18n';
import { errorKey, isErrorCode, knownError } from '../error-messages.ts';
// Shows an error in the user's language. A code the catalogs don't know gets
// the generic sentence with the code after it, so the user can report it. A
// value that is not a code is a sentence the server sent and is shown as is.
defineProps<{ code: string }>();
</script>
<template><bdi v-if="!isErrorCode(code)">{{ code }}</bdi><template v-else>{{ t(errorKey(code)) }}<template v-if="!knownError(code)">{{ ' ' }}<bdi dir="ltr">{{ code }}</bdi></template></template></template>
