package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// Managing contexts with /contexts. Callback data:
//
//	"ctx:add"        ask for the name of a new context
//	"ctx:ren:<ctx>"  ask for a new name
//	"ctx:del:<ctx>"  ask to confirm deletion
//	"ctx:rm:<ctx>"   delete (confirmed)
//	"ctx:ls"         show the contexts again
const contextsPrefix = "ctx:"

// Contexts shows the user's contexts with rename, delete and add buttons.
func (h *Handlers) Contexts(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	r, err := h.contextsView(ctx, u, "")
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}

// contextsView renders the contexts, with notice (the result of the last change) on top.
func (h *Handlers) contextsView(ctx context.Context, u identity.User, notice string) (Reply, error) {
	contexts, err := h.gtd.Contexts(ctx, u.ID)
	if err != nil {
		return Reply{}, err
	}
	text := i18n.T(u.Locale, i18n.ContextsTitle) + "\n\n" + i18n.T(u.Locale, i18n.ContextsHint)
	if notice != "" {
		text = notice + "\n\n" + text
	}
	rows := make([][]Button, 0, len(contexts)+1)
	for _, c := range contexts {
		id := encodeID(c.ID)
		rows = append(rows, []Button{
			{Text: c.Name, Data: contextsPrefix + "ren:" + id},
			{Text: "🗑", Data: contextsPrefix + "del:" + id},
		})
	}
	if len(contexts) < gtd.MaxContexts {
		rows = append(rows, []Button{{Text: i18n.T(u.Locale, i18n.AddContextButton), Data: contextsPrefix + "add"}})
	}
	return Reply{Text: text, Keyboard: rows}, nil
}

// manageContext handles the buttons of /contexts.
func (h *Handlers) manageContext(ctx context.Context, u identity.User, data string) (Response, error) {
	verb, arg, _ := strings.Cut(strings.TrimPrefix(data, contextsPrefix), ":")
	switch verb {
	case "add":
		return h.askContextName(ctx, u, Dialog{Step: stepNewContext}, i18n.T(u.Locale, i18n.AskContextName))
	case "ls":
		return h.replaceContextsView(ctx, u, "")
	}

	id, err := decodeID(arg)
	if err != nil {
		return Response{}, err
	}
	c, err := h.gtd.Context(ctx, u.ID, id)
	if errors.Is(err, gtd.ErrContextNotFound) { // deleted meanwhile: show what there is now
		return h.replaceContextsView(ctx, u, "")
	}
	if err != nil {
		return Response{}, err
	}

	switch verb {
	case "ren":
		prompt := fmt.Sprintf(i18n.T(u.Locale, i18n.AskContextRename), c.Name)
		return h.askContextName(ctx, u, Dialog{Step: stepRenameContext, ContextID: id}, prompt)
	case "del":
		confirm := Reply{
			Text: fmt.Sprintf(i18n.T(u.Locale, i18n.AskDeleteContext), c.Name),
			Keyboard: [][]Button{{
				{Text: i18n.T(u.Locale, i18n.Yes), Data: contextsPrefix + "rm:" + arg},
				{Text: i18n.T(u.Locale, i18n.No), Data: contextsPrefix + "ls"},
			}},
		}
		return Response{Replace: &confirm}, nil
	case "rm":
		var notice string
		switch err := h.gtd.DeleteContext(ctx, u.ID, id); {
		case errors.Is(err, gtd.ErrContextInUse):
			notice = fmt.Sprintf(i18n.T(u.Locale, i18n.ContextInUse), c.Name)
		case errors.Is(err, gtd.ErrLastContext):
			notice = i18n.T(u.Locale, i18n.ContextLast)
		case errors.Is(err, gtd.ErrContextNotFound):
		case err != nil:
			return Response{}, err
		default:
			notice = fmt.Sprintf(i18n.T(u.Locale, i18n.ContextDeleted), c.Name)
		}
		return h.replaceContextsView(ctx, u, notice)
	default:
		return Response{}, fmt.Errorf("unknown contexts callback %q", data)
	}
}

func (h *Handlers) replaceContextsView(ctx context.Context, u identity.User, notice string) (Response, error) {
	r, err := h.contextsView(ctx, u, notice)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// askContextName starts a dialog for a context name. The contexts message stays as it is.
func (h *Handlers) askContextName(ctx context.Context, u identity.User, d Dialog, prompt string) (Response, error) {
	if err := h.dialogs.Save(ctx, u.ID, d); err != nil {
		return Response{}, err
	}
	return send(Reply{Text: prompt, Prompt: true}), nil
}

// answerContextName adds or renames a context with the name the user replied with.
func (h *Handlers) answerContextName(ctx context.Context, u identity.User, d Dialog, name string) (Response, error) {
	var notice string
	var err error
	switch d.Step {
	case stepNewContext:
		var c gtd.Context
		if c, err = h.gtd.AddContext(ctx, u.ID, name); err == nil {
			notice = fmt.Sprintf(i18n.T(u.Locale, i18n.ContextAdded), c.Name)
		}
	case stepRenameContext:
		var old gtd.Context
		if old, err = h.gtd.Context(ctx, u.ID, d.ContextID); err == nil {
			if err = h.gtd.RenameContext(ctx, u.ID, d.ContextID, name); err == nil {
				notice = fmt.Sprintf(i18n.T(u.Locale, i18n.ContextRenamed), old.Name, name)
			}
		}
	default:
		return Response{}, fmt.Errorf("not a context dialog step %q", d.Step)
	}

	switch {
	case errors.Is(err, gtd.ErrContextName): // the dialog goes on: ask again
		return send(promptFor(u, i18n.ContextNameBad)), nil
	case errors.Is(err, gtd.ErrContextNameTaken):
		return send(promptFor(u, i18n.ContextNameTaken)), nil
	case errors.Is(err, gtd.ErrTooManyContexts):
		notice = fmt.Sprintf(i18n.T(u.Locale, i18n.ContextsTooMany), gtd.MaxContexts)
	case errors.Is(err, gtd.ErrContextNotFound): // deleted meanwhile
	case err != nil:
		return Response{}, err
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	r, err := h.contextsView(ctx, u, notice)
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}
