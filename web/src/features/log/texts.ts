import { plural, t } from "../../i18n";
import { formatDay, formatList } from "../../i18n/format";
import type { Change, Entry, Kind } from "./queries";

/** What has happened, in a few words. */
export function actionText(action: Entry["action"]): string {
  const texts: Record<Entry["action"], string> = {
    "access.ended": t("log.action.accessEnded"),
    "access.given": t("log.action.accessGiven"),
    "access.taken": t("log.action.accessTaken"),
    "access.granted": t("log.action.accessGranted"),
    "access.confirmed": t("log.action.accessConfirmed"),
    "access.drift_corrected": t("log.action.driftCorrected"),
    "access.drift_found": t("log.action.driftFound"),
    "access.drift_gone": t("log.action.driftGone"),
    "application.added": t("log.action.applicationAdded"),
    "application.changed": t("log.action.applicationChanged"),
    "application.reinstated": t("log.action.applicationReinstated"),
    "application.retired": t("log.action.applicationRetired"),
    "application.review_begun": t("log.action.reviewBegun"),
    "application.review_closed": t("log.action.reviewClosed"),
    "application.secret_renewed": t("log.action.secretRenewed"),
    "application.secret_shown": t("log.action.secretShown"),
    "person.changed": t("log.action.personChanged"),
    "person.deputy_chosen": t("log.action.deputyChosen"),
    "person.deputy_ended": t("log.action.deputyEnded"),
    "person.invited": t("log.action.personInvited"),
    "person.invited_again": t("log.action.personInvitedAgain"),
    "person.last_day_changed": t("log.action.lastDayChanged"),
    "person.left": t("log.action.personLeft"),
    "person.manager_changed": t("log.action.managerChanged"),
    "person.returned": t("log.action.personReturned"),
    "portal_role.ended": t("log.action.portalRoleEnded"),
    "portal_role.granted": t("log.action.portalRoleGranted"),
    "request.added": t("log.action.requestAdded"),
    "request.approved": t("log.action.requestApproved"),
    "request.cancelled": t("log.action.requestCancelled"),
    "request.passed_on": t("log.action.requestPassedOn"),
    "request.rejected": t("log.action.requestRejected"),
    "request.step_approved": t("log.action.requestStepApproved"),
    "role.added": t("log.action.roleAdded"),
    "role.changed": t("log.action.roleChanged"),
    "role.exclusion_added": t("log.action.exclusionAdded"),
    "role.exclusion_ended": t("log.action.exclusionEnded"),
  };
  return texts[action];
}

export const kindTexts = (): Record<Kind, string> => ({
  access: t("log.kind.access"),
  request: t("log.kind.request"),
  person: t("log.kind.person"),
  portal_role: t("log.kind.portalRole"),
  application: t("log.kind.application"),
  role: t("log.kind.role"),
});

export function fieldText(field: Change["field"]): string {
  const texts: Record<Change["field"], string> = {
    approver: t("log.field.approver"),
    approverKind: t("applications.roles.approver"),
    connection: t("applications.connection.title"),
    deputy: t("log.field.deputy"),
    difference: t("log.field.difference"),
    entityId: t("applications.form.entityId"),
    fields: t("log.field.fields"),
    firstDay: t("settings.deputy.firstDay"),
    key: t("applications.form.key"),
    lastDay: t("request.lastDay"),
    logoutUrl: t("applications.connect.logout"),
    manager: t("log.field.manager"),
    maxDays: t("log.field.maxDays"),
    otherRole: t("log.field.otherRole"),
    owner: t("applications.owner"),
    pkce: t("applications.form.pkce"),
    portalRole: t("log.field.portalRole"),
    reason: t("log.field.reason"),
    redirectUris: t("applications.form.redirects"),
    requestable: t("log.field.requestable"),
    critical: t("log.field.critical"),
    reviewMonths: t("reviews.schedule.title"),
    signatureAlgorithm: t("applications.connect.algorithm"),
    status: t("log.field.status"),
    step: t("log.field.step"),
    url: t("applications.address"),
  };
  return texts[field];
}

/** What a value of the log means. An unknown one stays as it is. */
export function valueText(
  field: Change["field"],
  values: string[] | undefined,
): string {
  if (!values?.length) {
    if (["approver", "manager", "owner"].includes(field))
      return t("applications.nobody");
    if (field === "reviewMonths") return t("reviews.schedule.never");
    return field === "maxDays" ? t("log.value.noLimit") : t("log.value.none");
  }
  const known: Partial<Record<Change["field"], Record<string, string>>> = {
    approverKind: {
      manager: t("applications.roles.byManager"),
      application_owner: t("applications.roles.byOwner"),
      person: t("applications.roles.byPerson"),
    },
    connection: {
      oidc: t("applications.connection.oidc"),
      saml: t("applications.connection.saml"),
      manual: t("applications.connection.manual"),
    },
    difference: {
      extra: t("log.value.extra"),
      missing: t("log.value.missing"),
    },
    fields: {
      name: t("log.value.name"),
      description: t("log.value.description"),
      email: t("people.email"),
    },
    pkce: { true: t("log.value.yes"), false: t("log.value.no") },
    portalRole: {
      administrator: t("people.administrator"),
      auditor: t("people.auditor"),
    },
    reason: {
      expired: t("log.value.expired"),
      extended: t("log.value.extended"),
      left: t("log.value.left"),
      review: t("log.value.review"),
    },
    requestable: { true: t("log.value.yes"), false: t("log.value.no") },
    critical: { true: t("log.value.yes"), false: t("log.value.no") },
    status: {
      active: t("people.status.active"),
      invited: t("people.status.invited"),
      left: t("people.status.left"),
      retired: t("applications.status.retired"),
    },
  };
  return formatList(
    values.map((value) => {
      if (field === "firstDay" || field === "lastDay") return formatDay(value);
      if (field === "maxDays")
        return plural("applications.roles.atMost", Number(value));
      if (field === "reviewMonths")
        return plural("reviews.schedule.months", Number(value));
      return known[field]?.[value] ?? value;
    }),
  );
}
