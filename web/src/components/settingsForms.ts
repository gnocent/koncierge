// The sections that have a form, by the key of the section: the page of the settings shows the tab "Form" (the default) for these, and the
// tab "YAML (expert)" for all. A section that is not here has the YAML text only. Each component takes the props below.
import type { Component } from 'svelte';
import type { SettingsSection } from '../lib/settings';
import SettingsMasking from './SettingsMasking.svelte';
import SettingsClusters from './SettingsClusters.svelte';
import SettingsAlerts from './SettingsAlerts.svelte';
import SettingsAssistant from './SettingsAssistant.svelte';
import SettingsExport from './SettingsExport.svelte';
import SettingsLdapForm from './SettingsLdapForm.svelte';
import SettingsTeams from './SettingsTeams.svelte';

export interface SectionFormProps {
  info: SettingsSection;
  /** The server runs without the sections of the database: nothing can be saved. */
  locked: boolean;
  /** A version was saved: the page reads the sections again. */
  onchange: () => void;
  /** The server answered 404 to a super administrator. */
  onlost: () => void;
  /** Shows what a version changed (the history). */
  onsee: (version: number) => void;
}

export const sectionForms: Record<string, Component<SectionFormProps>> = {
  clusters: SettingsClusters,
  teams: SettingsTeams,
  masking: SettingsMasking,
  alerts: SettingsAlerts,
  'auth.ldap': SettingsLdapForm,
  assistant: SettingsAssistant,
  export: SettingsExport,
};
