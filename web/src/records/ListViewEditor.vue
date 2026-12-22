<script setup lang="ts">
import { errorKey, knownError } from '../error-messages.ts';
import {
  computed,
  nextTick,
  onBeforeUnmount,
  reactive,
  ref,
  useId,
} from 'vue';
import { t } from '../i18n';
import type { Field } from '../api.ts';
import AppModal from '../app/AppModal.vue';
import FilterRow from './FilterRow.vue';
import {
  canEditView,
  canDeleteView,
  draftChanged,
  filterError,
  operators,
  writeView,
} from './list-view-state.ts';
import { deleteView, saveView, type ListView } from './list-views.ts';
const props = defineProps<{
  object: string;
  view: ListView;
  fields: Field[];
}>();
const emit = defineEmits<{ saved: [id?: string]; cancel: [] }>();
const draft = reactive<ListView>({
  ...props.view,
  filters: props.view.filters.map((f) => ({ ...f })),
  columns: [...props.view.columns],
});
const initial: ListView = {
  ...props.view,
  filters: props.view.filters.map((f) => ({ ...f })),
  columns: [...props.view.columns],
};
const dirty = computed(() => draftChanged(initial, draft));
const modal = ref<InstanceType<typeof AppModal>>();
const formId = useId();
const busy = ref(false);
const error = ref<ReturnType<typeof filterError> | null>(null);
const deleting = ref(false);
const form = ref<HTMLFormElement>();
const builtIn = computed(() => !!draft.builtin);
let active = true;
onBeforeUnmount(() => {
  active = false;
});
defineExpose({
  dirty,
  requestClose: async () => (await modal.value?.requestClose()) ?? false,
});
const available = computed(() =>
  props.fields.filter((f) => !['address', 'location'].includes(f.type)),
);
const filterFields = computed(() =>
  props.fields.filter((f) => operators(f).length),
);
const sortFields = computed(() =>
  props.fields.filter((f) => f.sortable !== false),
);
function addFilter() {
  const f = filterFields.value[0];
  if (f)
    draft.filters.push({
      field: f.name,
      operation: operators(f)[0]!,
      value: f.type === 'boolean' ? 'false' : '',
    });
}
function move(index: number, offset: number) {
  const next = index + offset;
  if (next < 0 || next >= draft.columns.length) return;
  const item = draft.columns.splice(index, 1)[0]!;
  draft.columns.splice(next, 0, item);
}
function asCopy() {
  draft.builtin = null;
  draft.id = '';
  draft.ownedByMe = true;
  draft.label = '';
  draft.developerName = '';
  draft.visibility = 'Private';
  error.value = null;
  deleting.value = false;
  void nextTick(() =>
    form.value?.querySelector<HTMLInputElement>('input')?.focus(),
  );
}
async function submit() {
  if (busy.value || !canEditView(draft)) return;
  busy.value = true;
  error.value = null;
  try {
    const result = await saveView(
      props.object,
      writeView(draft),
      draft.id || undefined,
    );
    if (active) emit('saved', result?.id ?? draft.id);
  } catch (e) {
    error.value = filterError(e);
  } finally {
    busy.value = false;
  }
}
async function remove() {
  if (busy.value || !canDeleteView(draft)) return;
  busy.value = true;
  error.value = null;
  try {
    await deleteView(props.object, draft.id);
    if (active) emit('saved');
  } catch (e) {
    error.value = filterError(e);
  } finally {
    busy.value = false;
  }
}
// A failed save shows the sentence for its code; the general list view
// sentence is for a code the catalogs don't know and for a failed request.
function bannerKey(e: { key: string; code: string }): string {
  return e.key === 'listView.saveError' && knownError(e.code) && e.code !== 'REQUEST_FAILED' ? errorKey(e.code) : e.key;
}
</script>
<template>
  <AppModal
    ref="modal"
    size="standard"
    :title="t(draft.id ? 'listView.edit' : 'listView.create')"
    :dirty="dirty"
    :busy="busy"
    :error="error ? t(bannerKey(error)) : undefined"
    :error-code="error && !knownError(error.code) ? error.code : undefined"
    open-on-mount
    @close="emit('cancel')"
  >
  <form
    :id="formId"
    ref="form"
    class="list-view-editor"
    :aria-label="t('listView.editor')"
    :aria-busy="busy"
    @submit.prevent="submit"
  >
    <p v-if="builtIn">{{ t('listView.builtinHint') }}</p>
    <fieldset :disabled="busy">
      <label
        >{{ t('listView.name')
        }}<input
          v-model="draft.label"
          :disabled="builtIn"
          required
          maxlength="80"
      /></label>
      <label
        >{{ t('listView.developerName')
        }}<input
          v-model="draft.developerName"
          :disabled="builtIn"
          required
          maxlength="80"
          pattern="[A-Za-z][A-Za-z0-9_]{0,79}"
          dir="ltr"
      /></label>
      <label
        >{{ t('listView.scope')
        }}<select :aria-label="t('listView.scope')" v-model="draft.filterScope" :disabled="builtIn">
          <option value="Everything">{{ t('listView.everything') }}</option>
          <option v-if="fields.some((f) => f.name === 'OwnerId')" value="Mine">
            {{ t('listView.mine') }}
          </option>
        </select></label
      >
      <label
        >{{ t('listView.visibility')
        }}<select :aria-label="t('listView.visibility')" v-model="draft.visibility" :disabled="builtIn">
          <option value="Private">{{ t('listView.private') }}</option>
          <option value="Everyone">{{ t('listView.everyone') }}</option>
        </select></label
      >
      <FilterRow
        :object="object"
        v-for="(filter, index) in draft.filters"
        :key="index"
        :model-value="filter"
        :fields="filterFields"
        :index="index"
        :disabled="builtIn || busy"
        :error="error?.row === index ? t(error.key) : undefined"
        @update:model-value="draft.filters[index] = $event"
        @remove="draft.filters.splice(index, 1)"
      />
      <button
        type="button"
        :disabled="
          builtIn || draft.filters.length >= 10 || !filterFields.length
        "
        @click="addFilter"
      >
        {{ t('listView.addFilter') }}
      </button>
      <fieldset>
        <legend>{{ t('listView.columns') }}</legend>
        <ol>
          <li v-for="(name, index) in draft.columns" :key="name">
            <bdi>{{ fields.find((f) => f.name === name)?.label ?? name }}</bdi>
            <button
              type="button"
              :disabled="index === 0"
              :aria-label="
                t('listView.moveUp', {
                  field: fields.find((f) => f.name === name)?.label ?? name,
                })
              "
              @click="move(index, -1)"
            >
              ↑
            </button>
            <button
              type="button"
              :disabled="index === draft.columns.length - 1"
              :aria-label="
                t('listView.moveDown', {
                  field: fields.find((f) => f.name === name)?.label ?? name,
                })
              "
              @click="move(index, 1)"
            >
              ↓
            </button>
            <button
              type="button"
              :disabled="draft.columns.length <= 1"
              :aria-label="
                t('listView.removeColumn', {
                  field: fields.find((f) => f.name === name)?.label ?? name,
                })
              "
              @click="draft.columns.splice(index, 1)"
            >
              {{ t('listView.remove') }}
            </button>
          </li>
        </ol>
        <label
          >{{ t('listView.addColumn')
          }}<select
            :aria-label="t('listView.addColumn')"
            :disabled="draft.columns.length >= 15"
            value=""
            @change="
              draft.columns.push(($event.target as HTMLSelectElement).value);
              ($event.target as HTMLSelectElement).value = '';
            "
          >
            <option value="" disabled>{{ t('field.none') }}</option>
            <option
              v-for="f in available.filter(
                (f) => !draft.columns.includes(f.name),
              )"
              :key="f.name"
              :value="f.name"
            >
              {{ f.label ?? f.name }}
            </option>
          </select></label
        >
      </fieldset>
      <label
        >{{ t('listView.sortField')
        }}<select :aria-label="t('listView.sortField')" v-model="draft.sortField" :disabled="builtIn">
          <option v-for="f in sortFields" :key="f.name" :value="f.name">
            {{ f.label ?? f.name }}
          </option>
        </select></label
      >
      <label
        >{{ t('listView.sortDirection')
        }}<select :aria-label="t('listView.sortDirection')" v-model="draft.sortDirection" :disabled="builtIn">
          <option value="ASC">{{ t('listView.ascending') }}</option>
          <option value="DESC">{{ t('listView.descending') }}</option>
        </select></label
      >
      <div class="editor-actions">
        <button v-if="draft.id" type="button" @click="asCopy">
          {{ t('listView.saveAs') }}
        </button>
        <button
          v-if="draft.id && !builtIn"
          :disabled="!canDeleteView(draft)"
          type="button"
          @click="deleting = true"
        >
          {{ t('listView.delete') }}
        </button>
      </div>
      <div
        v-if="deleting"
        role="group"
        :aria-label="t('listView.deleteConfirm')"
      >
        <p>{{ t('listView.deleteConfirm') }}</p>
        <button type="button" @click="remove">
          {{ t('listView.delete') }}
        </button>
        <button type="button" @click="deleting = false">
          {{ t('action.cancel') }}
        </button>
      </div>
    </fieldset>
  </form>
  <template #footer>
    <button type="button" :disabled="busy" @click="emit('cancel')">
      {{ t('action.cancel') }}
    </button>
    <button
      type="submit"
      class="p-primary"
      :form="formId"
      :disabled="busy || !canEditView(draft)"
    >
      {{ t('action.save') }}
    </button>
  </template>
  </AppModal>
</template>
<style scoped>
.list-view-editor {
  color: var(--p-ink);
}
.list-view-editor label {
  display: grid;
  gap: 0.3rem;
  margin-block: 0.75rem;
}
.list-view-editor :is(input, select) {
  max-inline-size: 100%;
  min-block-size: 2.5rem;
  background: var(--p-bg);
  color: var(--p-ink);
}
.list-view-editor fieldset {
  border: 1px solid var(--p-hair);
  min-inline-size: 0;
}
.editor-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem;
  margin-block: 1rem;
}
.list-view-editor li {
  margin-block: 0.5rem;
}
.list-view-editor li button {
  margin-inline-start: 0.5rem;
}
</style>
