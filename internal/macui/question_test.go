package macui_test

const askScript = `{"prompt": [{"match": "Ask", "elicitation": {"mode": "form", "toolCallId": "ask1", "message": "Two decisions",
  "requestedSchema": {"type": "object", "properties": {
    "question_0": {"type": "string", "title": "Scope", "description": "Where should the rate limit apply?",
      "oneOf": [{"const": "Per workspace", "title": "Per workspace"}, {"const": "Global", "title": "Global"}]},
    "question_0_custom": {"type": "string", "title": "Other"},
    "question_1": {"type": "array", "title": "Exempt", "description": "Which notifications should skip the limit?",
      "items": {"anyOf": [{"const": "Questions", "title": "Questions"}, {"const": "Cron failures", "title": "Cron failures"}]}},
    "question_1_custom": {"type": "string", "title": "Other"}}}}}]}`
