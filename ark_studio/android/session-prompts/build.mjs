// Rebuild the Android session prompt catalog from the same localized entries the web dialog uses.
import { writeFileSync } from 'node:fs';
import { BUILTIN_PROMPTS, sessionStartText, DEFAULT_PINS } from '../../web/js/starter-prompts.js';
import { entryTitle } from '../../web/js/prompt-library-model.js';
const project = {id:'{{project_id}}', name:'{{project_name}}'};
const entries = BUILTIN_PROMPTS.map(entry => {
  const row = {id:entry.id, unit:Boolean(entry.unit)};
  for (const lang of ['en','zh']) row[lang] = {
    title:entryTitle(entry,lang),
    text:sessionStartText(entry, project, {lang, unit:'{{unit}}'}),
  };
  return row;
});
writeFileSync(new URL('../app/src/main/assets/session-start.json', import.meta.url),
  JSON.stringify({pins:DEFAULT_PINS,entries},null,2)+'\n');
