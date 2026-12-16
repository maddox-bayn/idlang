export interface Question {
  id: string;
  question: string;
  options: string[];
  correctAnswer: string;
  translation?: string;
  example?: string;
}

export interface Lesson {
  revision?: number;
  challenge?: string;
  id: string;
  title: string;
  track_id?: string;
  level?: "Beginner" | "Intermediate" | "Advanced" | "Review";
  topic?: string;
  questions: Question[];
}

export interface TranslateResponse {
  sourceText?: string;
  translation: string;
  explanation?: string;
  source?: "dictionary" | "model";
  alternatives?: string[];
  model?: string;
  confidence?: number;
  source_lang?: string;
  target_lang?: string;
  timestamp?: string;
  /** Set when the loaded checkpoint cannot truly emit Idoma. */
  warning?: string;
}

export interface TranscriptionResponse {
  transcription: string;
  language: string;
  confidence: number;
  model?: string;
  timestamp?: string;
}

export interface FullPipelineResponse {
  transcription: TranscriptionResponse;
  translation: TranslateResponse;
  audio?: string;
  audioFormat?: string;
  voiceWarning?: string;
  timestamp?: string;
}

export interface User {
  id: string;
  username: string;
  display_name: string;
  native_name?: string;
  avatar_url?: string;
  bio?: string;
  dialect?: string;
  region?: string;
  native_speaker?: boolean;
  role?: string;
  created_at?: string;
}

export interface ConnectionUserItem {
  user: User;
  connection_id: string;
  created_at: string;
}

export interface ConnectionsResponse {
  connected: ConnectionUserItem[];
  incoming: ConnectionUserItem[];
  outgoing: ConnectionUserItem[];
}

export type MediaType = "text" | "image" | "audio" | "video";

export interface Post {
  id: string;
  user_id: string;
  author?: User;
  content: string;
  media_type: MediaType;
  media_url?: string;
  playback_url?: string;
  poster_url?: string;
  tags?: string[];
  like_count?: number;
  liked?: boolean;
  comment_count?: number;
  created_at: string;
}

export interface PostComment {
  id: string;
  post_id: string;
  user_id: string;
  author: string;
  body: string;
  created_at: string;
}

export interface SavedItem {
  item_type: "translation" | "post";
  item_id: string;
  title: string;
  body: string;
  created_at: string;
}

export type ConnectionStatus = "none" | "pending" | "connected" | "blocked";

export interface DirectMessage {
  pinned?: boolean;
  deleted?: boolean;
  edited?: boolean;
  revision?: number;
  id: string;
  sender_id: string;
  receiver_id: string;
  body: string;
  is_read: boolean;
  created_at: string;
}

export interface Book {
  price_kobo?: number;
  sample_text?: string;
  locked?: boolean;
  owned?: boolean;
  sales?: number;
  earnings_kobo?: number;
  id: string;
  title: string;
  author: string;
  uploaded_by: string;
  file_url?: string;
  description?: string;
  content_text?: string;
  has_file?: boolean;
  mime?: string;
  kind?: string;
  language?: string;
  license?: string;
  status?: string;
  created_at?: string;
}

export type FluencyTier = "beginner" | "intermediate" | "advanced";

export interface LearningProfile {
  user_id: string;
  completed_tracks: string[];
  xp_points: number;
  fluency_tier: FluencyTier;
  created_at?: string;
  updated_at?: string;
}

export interface LearningTrack {
  id: string;
  lesson_id: string;
  step: number;
  title: string;
  description: string;
  xp_reward: number;
  category: string;
  status: "completed" | "active" | "locked";
}

export interface ProfileResponse {
  user: User;
  is_owner: boolean;
  connection_status: ConnectionStatus;
  connection_direction?: string;
  learning_profile: LearningProfile | null;
  posts: Post[];
  connection_count: number;
}

