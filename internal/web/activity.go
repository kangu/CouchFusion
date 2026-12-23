package web

import (
	"net/http"

	"github.com/nuxt-apps/couchfusion/internal/app"
	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

func (h apiHandler) workspaceActivity(writer http.ResponseWriter, request *http.Request) {
	workspaceID, ok := pathID(writer, request, "workspaceId")
	if !ok {
		return
	}
	summary, err := h.application.WorkspaceActivity(request.Context(), workspaceID)
	if err != nil {
		writeApplicationError(writer, err)
		return
	}
	writeData(writer, http.StatusOK, summary)
}

func (h apiHandler) jobEvents(writer http.ResponseWriter, request *http.Request) {
	jobID, ok := pathID(writer, request, "jobId")
	if !ok {
		return
	}
	after, ok := lastEventID(writer, request)
	if !ok {
		return
	}
	events, unsubscribe, err := h.application.SubscribeJob(jobID, after)
	if err != nil {
		writeApplicationError(writer, err)
		return
	}
	defer unsubscribe()
	serveSSE(writer, request, "job", func(send func(uint64, any) bool) {
		for {
			select {
			case <-request.Context().Done():
				return
			case event, open := <-events:
				if !open || !send(event.ID, event) {
					return
				}
			}
		}
	})
}

func (h apiHandler) processEvents(writer http.ResponseWriter, request *http.Request) {
	processID, ok := pathID(writer, request, "processId")
	if !ok {
		return
	}
	after, ok := lastEventID(writer, request)
	if !ok {
		return
	}
	events, unsubscribe, err := h.application.SubscribeProcess(processID, after)
	if err != nil {
		writeApplicationError(writer, err)
		return
	}
	defer unsubscribe()
	serveSSE(writer, request, "process", func(send func(uint64, any) bool) {
		for {
			select {
			case <-request.Context().Done():
				return
			case event, open := <-events:
				if !open || !send(event.ID, event) {
					return
				}
			}
		}
	})
}

func (h apiHandler) agentConversationEvents(writer http.ResponseWriter, request *http.Request) {
	conversationID, ok := pathID(writer, request, "conversationId")
	if !ok {
		return
	}
	after, ok := lastEventID(writer, request)
	if !ok {
		return
	}
	events, err := h.application.SubscribeAgentConversation(request.Context(), conversationID, after)
	if err != nil {
		writeApplicationError(writer, err)
		return
	}
	serveSSE(writer, request, "conversation", func(send func(uint64, any) bool) {
		for {
			select {
			case <-request.Context().Done():
				return
			case event, open := <-events:
				if !open || !send(event.Sequence, event) {
					return
				}
			}
		}
	})
}

func lastEventID(writer http.ResponseWriter, request *http.Request) (uint64, bool) {
	parsed, err := controlapi.Cursor(request)
	if err != nil {
		writeApplicationError(writer, app.ValidationError("lastEventId", "Last event ID is invalid"))
		return 0, false
	}
	return parsed, true
}

func serveSSE(writer http.ResponseWriter, request *http.Request, eventName string, stream func(func(uint64, any) bool)) {
	if s := controlapi.StartStream(writer, eventName); s != nil {
		stream(s.Send)
	}
}
