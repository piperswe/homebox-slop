export enum AttachmentTypes {
  Photo = "photo",
  Manual = "manual",
  Warranty = "warranty",
  Attachment = "attachment",
  Receipt = "receipt",
  TechnicalReference = "technical_reference",
  ServiceManual = "service_manual",
  SafetyRegulatory = "safety_regulatory",
  Provenance = "provenance",
  Configuration = "configuration",
  ServiceHistory = "service_history",
  Video = "video",
}

export type Result<T> = {
  item: T;
};

export interface PaginationResult<T> {
  items: T[];
  page: number;
  pageSize: number;
  total: number;
}
