import { BaseAPI, route } from "../base";
import type { QueryValue } from "../base/urls";
import type {
  CatalogAdoptionInput,
  CatalogAdoptionPreview,
  CatalogIdentityPage,
  CatalogMatchInput,
  CatalogMatchResult,
  CatalogObservationUpdate,
  ConnectorGrantInput,
  ConnectorGrantIssued,
  ConnectorDiagnosticApproval,
  ConnectorDiagnosticConfirmation,
  ConnectorView,
  GarageVehicleDefinitions,
  GarageReminderStatus,
  MeterList,
  MeterSummary,
  MeterUpdate,
  ReadingCorrectionPage,
  ReadingUpdate,
  ReadingView,
  UsagePage,
  VehicleDetail,
  VehiclePage,
  VehicleReview,
  VehicleUpdate,
  EquipmentRoleUpdate,
  HistoricalService,
  HistoricalServiceInput,
  OperationUpdate,
  ProviderUpdate,
  ReconcileServiceInput,
  ServiceAnswerSuggestion,
  ServiceCommand,
  ServiceHistoryPage,
  ServiceInvoiceInput,
  ServiceInvoiceView,
  ServiceOperation,
  ServiceProvider,
  ServiceRole,
  ServiceVisit,
  ServiceVisitInput,
  ScheduleCompletionUpdate,
  ScheduleConditionUpdate,
  ScheduleContextUpdate,
  ScheduleDecisionUpdate,
  SchedulePlanClone,
  SchedulePlanUpdate,
  ScheduleRuleRevisions,
  ScheduleRuleUpdate,
  ScheduleWriteResult,
  ServiceAppointmentCompletion,
  ServiceAppointmentPage,
  ServiceAppointmentUpdate,
  ServiceAppointmentView,
  ServiceScheduleSnapshot,
  ServiceUpcomingPage,
  CustomerIssueEvidence,
  IssueChecklistInput,
  IssueDetail,
  IssueEdit,
  IssueFollowupInput,
  IssueInspectionInput,
  IssueInspectionsPage,
  IssueObservationInput,
  IssuePage,
  IssueTransitionInput,
  IssueVisitInput,
  IssueWriteResult,
  RestorationProjectInput,
  RestorationProjectsPage,
  RestorationProjectView,
  RestorationTaskInput,
} from "../types/data-contracts";

function issueQuery(params: Record<string, QueryValue>) {
  return Object.fromEntries(Object.entries(params).filter(([, value]) => value != null));
}

export class GarageAPI extends BaseAPI {
  issues(tenant: string, itemId: string, params: Record<string, QueryValue> = {}, signal?: AbortSignal) {
    return this.http.get<IssuePage>({
      url: route(`/entities/${itemId}/issues`, issueQuery(params)),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  issueDetail(
    tenant: string,
    itemId: string,
    recordId: string,
    params: Record<string, QueryValue> = {},
    signal?: AbortSignal
  ) {
    return this.http.get<IssueDetail>({
      url: route(`/entities/${itemId}/issues/${recordId}`, issueQuery(params)),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  customerIssue(
    tenant: string,
    itemId: string,
    recordId: string,
    params: Record<string, QueryValue> = {},
    signal?: AbortSignal
  ) {
    return this.http.get<CustomerIssueEvidence>({
      url: route(`/entities/${itemId}/issues/${recordId}/customer-history`, issueQuery(params)),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  issueInspections(tenant: string, itemId: string, params: Record<string, QueryValue> = {}, signal?: AbortSignal) {
    return this.http.get<IssueInspectionsPage>({
      url: route(`/entities/${itemId}/inspections`, issueQuery(params)),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  restorationProjects(tenant: string, itemId: string, params: Record<string, QueryValue> = {}, signal?: AbortSignal) {
    return this.http.get<RestorationProjectsPage>({
      url: route(`/entities/${itemId}/restoration-projects`, issueQuery(params)),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  restorationProject(
    tenant: string,
    itemId: string,
    recordId: string,
    params: Record<string, QueryValue> = {},
    signal?: AbortSignal
  ) {
    return this.http.get<RestorationProjectView>({
      url: route(`/entities/${itemId}/restoration-projects/${recordId}`, issueQuery(params)),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveIssue(tenant: string, itemId: string, recordId: string | undefined, body: IssueEdit, signal?: AbortSignal) {
    const path = `/entities/${itemId}/issues`;
    const headers = { "X-Tenant": tenant };

    if (recordId) {
      return this.http.put<IssueEdit, IssueWriteResult>({ url: route(`${path}/${recordId}`), headers, body, signal });
    }
    return this.http.post<IssueEdit, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  transitionIssue(tenant: string, itemId: string, recordId: string, body: IssueTransitionInput, signal?: AbortSignal) {
    const path = `/entities/${itemId}/issues/${recordId}/transitions`;
    const headers = { "X-Tenant": tenant };
    return this.http.post<IssueTransitionInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  recordIssueObservation(
    tenant: string,
    itemId: string,
    recordId: string,
    body: IssueObservationInput,
    signal?: AbortSignal
  ) {
    const path = `/entities/${itemId}/issues/${recordId}/observations`;
    const headers = { "X-Tenant": tenant };
    return this.http.post<IssueObservationInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  linkIssueVisit(tenant: string, itemId: string, recordId: string, body: IssueVisitInput, signal?: AbortSignal) {
    const path = `/entities/${itemId}/issues/${recordId}/visits`;
    const headers = { "X-Tenant": tenant };
    return this.http.post<IssueVisitInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  saveIssueFollowup(
    tenant: string,
    itemId: string,
    parentId: string,
    recordId: string | undefined,
    body: IssueFollowupInput,
    signal?: AbortSignal
  ) {
    const path = `/entities/${itemId}/issues/${parentId}/followups`;
    const headers = { "X-Tenant": tenant };

    if (recordId) {
      return this.http.put<IssueFollowupInput, IssueWriteResult>({
        url: route(`${path}/${recordId}`),
        headers,
        body,
        signal,
      });
    }
    return this.http.post<IssueFollowupInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  saveIssueChecklist(
    tenant: string,
    itemId: string,
    recordId: string | undefined,
    body: IssueChecklistInput,
    signal?: AbortSignal
  ) {
    const path = `/entities/${itemId}/inspection-checklists`;
    const headers = { "X-Tenant": tenant };

    if (recordId) {
      return this.http.put<IssueChecklistInput, IssueWriteResult>({
        url: route(`${path}/${recordId}`),
        headers,
        body,
        signal,
      });
    }
    return this.http.post<IssueChecklistInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  recordIssueInspection(tenant: string, itemId: string, body: IssueInspectionInput, signal?: AbortSignal) {
    const path = `/entities/${itemId}/inspections`;
    const headers = { "X-Tenant": tenant };
    return this.http.post<IssueInspectionInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  saveRestorationProject(
    tenant: string,
    itemId: string,
    recordId: string | undefined,
    body: RestorationProjectInput,
    signal?: AbortSignal
  ) {
    const path = `/entities/${itemId}/restoration-projects`;
    const headers = { "X-Tenant": tenant };

    if (recordId) {
      return this.http.put<RestorationProjectInput, IssueWriteResult>({
        url: route(`${path}/${recordId}`),
        headers,
        body,
        signal,
      });
    }
    return this.http.post<RestorationProjectInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  saveRestorationTask(
    tenant: string,
    itemId: string,
    parentId: string,
    recordId: string | undefined,
    body: RestorationTaskInput,
    signal?: AbortSignal
  ) {
    const path = `/entities/${itemId}/restoration-projects/${parentId}/tasks`;
    const headers = { "X-Tenant": tenant };

    if (recordId) {
      return this.http.put<RestorationTaskInput, IssueWriteResult>({
        url: route(`${path}/${recordId}`),
        headers,
        body,
        signal,
      });
    }
    return this.http.post<RestorationTaskInput, IssueWriteResult>({ url: route(path), headers, body, signal });
  }

  reminderStatus(tenant: string, signal?: AbortSignal) {
    return this.http.get<GarageReminderStatus>({
      url: route("/garage/reminders"),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  serviceAppointments(tenant: string, item: string, cursor?: string, signal?: AbortSignal) {
    return this.http.get<ServiceAppointmentPage>({
      url: route(`/entities/${item}/appointments`, cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  serviceAppointment(tenant: string, item: string, id: string, signal?: AbortSignal) {
    return this.http.get<ServiceAppointmentView>({
      url: route(`/entities/${item}/appointments/${id}`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveServiceAppointment(tenant: string, item: string, id: string | undefined, body: ServiceAppointmentUpdate) {
    const headers = { "X-Tenant": tenant };
    if (id) {
      return this.http.put<ServiceAppointmentUpdate, ServiceAppointmentView>({
        url: route(`/entities/${item}/appointments/${id}`),
        headers,
        body,
      });
    }
    return this.http.post<ServiceAppointmentUpdate, ServiceAppointmentView>({
      url: route(`/entities/${item}/appointments`),
      headers,
      body,
    });
  }

  cancelServiceAppointment(tenant: string, item: string, id: string, body: ServiceCommand) {
    return this.http.post<ServiceCommand, ServiceAppointmentView>({
      url: route(`/entities/${item}/appointments/${id}/cancel`),
      headers: { "X-Tenant": tenant },
      body,
    });
  }

  completeServiceAppointment(
    tenant: string,
    item: string,
    id: string,
    body: ServiceAppointmentCompletion,
    preview: boolean
  ) {
    return this.http.post<ServiceAppointmentCompletion, ServiceVisit>({
      url: route(`/entities/${item}/appointments/${id}/complete${preview ? "/preview" : ""}`),
      headers: { "X-Tenant": tenant },
      body,
    });
  }

  connectors(tenant: string, id: string, signal?: AbortSignal) {
    return this.http.get<ConnectorView>({
      url: route(`/entities/${id}/connectors`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  issueConnector(tenant: string, id: string, body: ConnectorGrantInput, rotateId?: string, signal?: AbortSignal) {
    const path = rotateId ? `/entities/${id}/connectors/${rotateId}/rotate` : `/entities/${id}/connectors`;
    return this.http.post<ConnectorGrantInput, ConnectorGrantIssued>({
      url: route(path),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  disconnectConnector(tenant: string, id: string, connectorId: string, signal?: AbortSignal) {
    return this.http.delete<void>({
      url: route(`/entities/${id}/connectors/${connectorId}`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  dismissConnectorDraft(tenant: string, id: string, draftId: string, signal?: AbortSignal) {
    return this.http.delete<void>({
      url: route(`/entities/${id}/connector-drafts/${draftId}`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  confirmConnectorDraft(
    tenant: string,
    id: string,
    draftId: string,
    body: ConnectorDiagnosticApproval,
    signal?: AbortSignal
  ) {
    return this.http.post<ConnectorDiagnosticApproval, ConnectorDiagnosticConfirmation>({
      url: route(`/entities/${id}/connector-drafts/${draftId}/confirm`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  list(tenant: string, params: Record<string, QueryValue>, signal?: AbortSignal) {
    return this.http.get<VehiclePage>({ url: route("/garage", params), headers: { "X-Tenant": tenant }, signal });
  }

  definitions(tenant: string, signal?: AbortSignal) {
    return this.http.get<GarageVehicleDefinitions>({
      url: route("/garage/definitions"),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  get(tenant: string, id: string, identifiers = false, signal?: AbortSignal) {
    return this.http.get<VehicleDetail>({
      url: route(`/entities/${id}/vehicle`, identifiers ? { identifiers: true } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  preview(tenant: string, id: string, body: VehicleUpdate, signal?: AbortSignal) {
    return this.http.post<VehicleUpdate, VehicleReview>({
      url: route(`/entities/${id}/vehicle/preview`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  save(tenant: string, id: string, body: VehicleUpdate, signal?: AbortSignal) {
    return this.http.put<VehicleUpdate, VehicleDetail>({
      url: route(`/entities/${id}/vehicle`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  meters(tenant: string, id: string, cursor?: string | null, signal?: AbortSignal) {
    return this.http.get<MeterList>({
      url: route(`/entities/${id}/meters`, cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  meterHistory(tenant: string, id: string, meterId: string, cursor?: string | null, signal?: AbortSignal) {
    return this.http.get<UsagePage>({
      url: route(`/entities/${id}/meters/${meterId}`, cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveMeter(tenant: string, id: string, meterId: string | undefined, body: MeterUpdate, signal?: AbortSignal) {
    const headers = { "X-Tenant": tenant };
    if (meterId) {
      return this.http.put<MeterUpdate, MeterSummary>({
        url: route(`/entities/${id}/meters/${meterId}`),
        headers,
        body,
        signal,
      });
    }
    return this.http.post<MeterUpdate, MeterSummary>({
      url: route(`/entities/${id}/meters`),
      headers,
      body,
      signal,
    });
  }

  saveReading(
    tenant: string,
    id: string,
    meterId: string,
    readingId: string | undefined,
    body: ReadingUpdate,
    preview: boolean,
    signal?: AbortSignal
  ) {
    const path = `/entities/${id}/meters/${meterId}/readings` + (readingId ? `/${readingId}` : "");
    const headers = { "X-Tenant": tenant };
    if (readingId && !preview) {
      return this.http.put<ReadingUpdate, ReadingView>({ url: route(path), headers, body, signal });
    }
    const url = route(preview ? `${path}/preview` : path);
    return this.http.post<ReadingUpdate, ReadingView>({ url, headers, body, signal });
  }

  readingCorrections(
    tenant: string,
    id: string,
    meterId: string,
    readingId: string,
    cursor?: string | null,
    signal?: AbortSignal
  ) {
    return this.http.get<ReadingCorrectionPage>({
      url: route(`/entities/${id}/meters/${meterId}/readings/${readingId}/corrections`, cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }
  serviceHistory(tenant: string, itemId?: string, params: Record<string, QueryValue> = {}, signal?: AbortSignal) {
    const path = itemId ? `/entities/${itemId}/service-history` : "/garage/service-history";
    return this.http.get<ServiceHistoryPage>({ url: route(path, params), headers: { "X-Tenant": tenant }, signal });
  }

  catalogIdentities(tenant: string, params: Record<string, QueryValue>, signal?: AbortSignal) {
    return this.http.get<CatalogIdentityPage>({
      url: route("/garage/catalog/identities", params),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  catalogMatches(tenant: string, itemId: string, body: CatalogMatchInput, signal?: AbortSignal) {
    return this.http.post<CatalogMatchInput, CatalogMatchResult>({
      url: route(`/entities/${itemId}/catalog/matches`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  previewCatalog(tenant: string, itemId: string, body: CatalogAdoptionInput, signal?: AbortSignal) {
    return this.http.post<CatalogAdoptionInput, CatalogAdoptionPreview>({
      url: route(`/entities/${itemId}/catalog/preview`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  adoptCatalog(tenant: string, itemId: string, body: CatalogAdoptionInput, signal?: AbortSignal) {
    return this.http.post<CatalogAdoptionInput, ScheduleWriteResult>({
      url: route(`/entities/${itemId}/catalog/adopt`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  saveCatalogObservation(
    tenant: string,
    itemId: string,
    roleId: string,
    body: CatalogObservationUpdate,
    signal?: AbortSignal
  ) {
    return this.http.post<CatalogObservationUpdate, ScheduleWriteResult>({
      url: route(`/entities/${itemId}/catalog/observations/${roleId}`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  serviceSchedules(tenant: string, itemId: string, signal?: AbortSignal) {
    return this.http.get<ServiceScheduleSnapshot>({
      url: route(`/entities/${itemId}/schedules`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  upcomingService(tenant: string, cursor?: string | null, signal?: AbortSignal) {
    return this.http.get<ServiceUpcomingPage>({
      url: route("/garage/upcoming-maintenance", cursor ? { cursor } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveSchedulePlan(
    tenant: string,
    itemId: string,
    id: string | undefined,
    body: SchedulePlanUpdate,
    signal?: AbortSignal
  ) {
    return this.scheduleSave(tenant, `/entities/${itemId}/schedules`, id, body, signal);
  }

  cloneSchedulePlan(tenant: string, itemId: string, id: string, body: SchedulePlanClone, signal?: AbortSignal) {
    return this.scheduleSave(tenant, `/entities/${itemId}/schedules/${id}/clone`, undefined, body, signal);
  }

  saveScheduleRule(
    tenant: string,
    itemId: string,
    planId: string,
    id: string | undefined,
    body: ScheduleRuleUpdate,
    signal?: AbortSignal
  ) {
    return this.scheduleSave(tenant, `/entities/${itemId}/schedules/${planId}/rules`, id, body, signal);
  }

  previewScheduleRule(
    tenant: string,
    itemId: string,
    planId: string,
    id: string | undefined,
    body: ScheduleRuleUpdate,
    signal?: AbortSignal
  ) {
    const path = `/entities/${itemId}/schedules/${planId}/rules` + (id ? `/${id}` : "");
    return this.http.post<ScheduleRuleUpdate, ServiceScheduleSnapshot>({
      url: route(`${path}/preview`),
      headers: { "X-Tenant": tenant },
      body,
      signal,
    });
  }

  scheduleRuleRevisions(
    tenant: string,
    itemId: string,
    planId: string,
    ruleId: string,
    before?: number,
    signal?: AbortSignal
  ) {
    return this.http.get<ScheduleRuleRevisions>({
      url: route(`/entities/${itemId}/schedules/${planId}/rules/${ruleId}/revisions`, before ? { before } : {}),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveScheduleContext(
    tenant: string,
    itemId: string,
    id: string | undefined,
    body: ScheduleContextUpdate,
    signal?: AbortSignal
  ) {
    return this.scheduleSave(tenant, `/entities/${itemId}/schedules/events`, id, body, signal);
  }

  saveScheduleCondition(
    tenant: string,
    itemId: string,
    id: string | undefined,
    body: ScheduleConditionUpdate,
    signal?: AbortSignal
  ) {
    return this.scheduleSave(tenant, `/entities/${itemId}/schedules/conditions`, id, body, signal);
  }

  applyScheduleDecision(tenant: string, itemId: string, body: ScheduleDecisionUpdate, signal?: AbortSignal) {
    return this.scheduleSave(tenant, `/entities/${itemId}/schedules/decisions`, undefined, body, signal);
  }

  linkScheduleCompletion(tenant: string, itemId: string, body: ScheduleCompletionUpdate, signal?: AbortSignal) {
    return this.scheduleSave(tenant, `/entities/${itemId}/schedules/completions`, undefined, body, signal);
  }

  deleteScheduleRecord(
    tenant: string,
    itemId: string,
    resource: "plan" | "events" | "conditions",
    id: string,
    input: Pick<SchedulePlanUpdate, "requestKey" | "expectedRevision">
  ) {
    const path = `/entities/${itemId}/schedules` + (resource === "plan" ? "" : `/${resource}`);
    return this.http.delete<ScheduleWriteResult>({
      url: route(`${path}/${id}`, { ...input }),
      headers: { "X-Tenant": tenant },
    });
  }

  private scheduleSave<T>(tenant: string, path: string, id: string | undefined, body: T, signal?: AbortSignal) {
    const headers = { "X-Tenant": tenant };
    return id
      ? this.http.put<T, ScheduleWriteResult>({ url: route(`${path}/${id}`), headers, body, signal })
      : this.http.post<T, ScheduleWriteResult>({ url: route(path), headers, body, signal });
  }

  serviceOperations(tenant: string, itemId: string, signal?: AbortSignal) {
    return this.http.get<ServiceOperation[]>({
      url: route(`/entities/${itemId}/service-operations`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  serviceAnswerSuggestion(tenant: string, itemId: string, operation: string, revision: number, roleId?: string) {
    return this.http.get<ServiceAnswerSuggestion>({
      url: route(`/entities/${itemId}/service-operations/answers`, {
        operation,
        revision,
        ...(roleId ? { roleId } : {}),
      }),
      headers: { "X-Tenant": tenant },
    });
  }

  serviceEvidenceURL(tenant: string, itemId: string, attachmentId: string) {
    return route(`/entities/${itemId}/attachments/${attachmentId}`, {
      tenant,
      garageEvidence: true,
      ...(this.attachmentToken ? { access_token: this.attachmentToken } : {}),
    });
  }

  serviceProviders(tenant: string, signal?: AbortSignal) {
    return this.http.get<ServiceProvider[]>({
      url: route("/garage/providers"),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveServiceProvider(tenant: string, id: string | undefined, body: ProviderUpdate) {
    const headers = { "X-Tenant": tenant };
    return id
      ? this.http.put<ProviderUpdate, ServiceProvider>({ url: route(`/garage/providers/${id}`), headers, body })
      : this.http.post<ProviderUpdate, ServiceProvider>({ url: route("/garage/providers"), headers, body });
  }

  saveServiceOperation(tenant: string, body: OperationUpdate) {
    return this.http.post<OperationUpdate, ServiceOperation>({
      url: route("/garage/operations"),
      headers: { "X-Tenant": tenant },
      body,
    });
  }

  equipmentRoles(tenant: string, itemId: string, signal?: AbortSignal) {
    return this.http.get<ServiceRole[]>({
      url: route(`/entities/${itemId}/equipment-roles`),
      headers: { "X-Tenant": tenant },
      signal,
    });
  }

  saveEquipmentRole(tenant: string, itemId: string, id: string | undefined, body: EquipmentRoleUpdate) {
    const path = `/entities/${itemId}/equipment-roles`;
    const headers = { "X-Tenant": tenant };
    return id
      ? this.http.put<EquipmentRoleUpdate, ServiceRole>({ url: route(`${path}/${id}`), headers, body })
      : this.http.post<EquipmentRoleUpdate, ServiceRole>({ url: route(path), headers, body });
  }

  serviceVisit(tenant: string, itemId: string, id: string) {
    return this.http.get<ServiceVisit>({
      url: route(`/entities/${itemId}/visits/${id}`),
      headers: { "X-Tenant": tenant },
    });
  }

  saveServiceVisit(tenant: string, itemId: string, id: string | undefined, body: ServiceVisitInput, preview = false) {
    const path = `/entities/${itemId}/visits` + (id ? `/${id}` : "");
    const headers = { "X-Tenant": tenant };
    return id && !preview
      ? this.http.put<ServiceVisitInput, ServiceVisit>({ url: route(path), headers, body })
      : this.http.post<ServiceVisitInput, ServiceVisit>({
          url: route(preview ? `${path}/preview` : path),
          headers,
          body,
        });
  }

  deleteServiceVisit(tenant: string, itemId: string, id: string, command: ServiceCommand) {
    return this.http.delete<void>({
      url: route(`/entities/${itemId}/visits/${id}`, { ...command }),
      headers: { "X-Tenant": tenant },
    });
  }

  historicalService(tenant: string, itemId: string, id: string) {
    return this.http.get<HistoricalService>({
      url: route(`/entities/${itemId}/historical-services/${id}`),
      headers: { "X-Tenant": tenant },
    });
  }

  saveHistoricalService(tenant: string, itemId: string, id: string | undefined, body: HistoricalServiceInput) {
    const path = `/entities/${itemId}/historical-services`;
    const headers = { "X-Tenant": tenant };
    return id
      ? this.http.put<HistoricalServiceInput, HistoricalService>({ url: route(`${path}/${id}`), headers, body })
      : this.http.post<HistoricalServiceInput, HistoricalService>({ url: route(path), headers, body });
  }

  deleteHistoricalService(tenant: string, itemId: string, id: string, command: ServiceCommand) {
    return this.http.delete<void>({
      url: route(`/entities/${itemId}/historical-services/${id}`, { ...command }),
      headers: { "X-Tenant": tenant },
    });
  }

  reconcileHistoricalService(tenant: string, itemId: string, id: string, body: ReconcileServiceInput) {
    return this.http.post<ReconcileServiceInput, ServiceVisit>({
      url: route(`/entities/${itemId}/historical-services/${id}/reconcile`),
      headers: { "X-Tenant": tenant },
      body,
    });
  }

  undoServiceReconciliation(tenant: string, itemId: string, id: string, body: ServiceCommand) {
    return this.http.post<ServiceCommand, HistoricalService>({
      url: route(`/entities/${itemId}/historical-services/${id}/undo-reconciliation`),
      headers: { "X-Tenant": tenant },
      body,
    });
  }

  serviceInvoice(tenant: string, id: string) {
    return this.http.get<ServiceInvoiceView>({
      url: route(`/garage/service-invoices/${id}`),
      headers: { "X-Tenant": tenant },
    });
  }

  saveServiceInvoice(tenant: string, id: string | undefined, body: ServiceInvoiceInput) {
    const headers = { "X-Tenant": tenant };
    return id
      ? this.http.put<ServiceInvoiceInput, ServiceInvoiceView>({
          url: route(`/garage/service-invoices/${id}`),
          headers,
          body,
        })
      : this.http.post<ServiceInvoiceInput, ServiceInvoiceView>({
          url: route("/garage/service-invoices"),
          headers,
          body,
        });
  }

  deleteServiceInvoice(tenant: string, id: string, command: ServiceCommand) {
    return this.http.delete<void>({
      url: route(`/garage/service-invoices/${id}`, { ...command }),
      headers: { "X-Tenant": tenant },
    });
  }
}
