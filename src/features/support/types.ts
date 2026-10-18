export interface SupportMessage {
  id: number;
  sender: 'customer' | 'owner';
  body: string;
  created_at: string;
}
export interface SupportThread {
  id: number;
  store_id: number | null;
  address: string;
  topic: string;
  status: 'waiting' | 'answered' | 'closed' | 'erased';
  created_at: string;
  updated_at: string;
  expires_at: string;
  messages?: SupportMessage[];
}
export interface SupportConfig {
  ready: boolean;
  consent_version: number;
  consent: string;
}
export const supportTopics: Record<string, string> = {
  order: 'Вопрос о заказе',
  menu: 'Меню и состав',
  technical: 'Проблема с приложением',
  other: 'Другое',
};
export const supportStatuses: Record<string, string> = {
  waiting: 'Ждёт ответа',
  answered: 'Есть ответ',
  closed: 'Завершено',
};
