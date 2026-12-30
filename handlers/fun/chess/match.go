package chess

import (
	"context"
	"fmt"
	"net/http"
	"oj/api"
	"oj/handlers/layout"
	"oj/internal/link"
	"oj/internal/middleware/auth"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/notnil/chess"
	g "maragu.dev/gomponents"
	h "maragu.dev/gomponents/html"
)

func (s *service) HandleMatch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := layout.FromContext(ctx)
	matchID, _ := strconv.Atoi(chi.URLParam(r, "matchID"))
	match, err := s.Queries.ChessMatchByID(ctx, int64(matchID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	board, err := gameStateFromMatch(match)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	currentUser := auth.FromContext(ctx)
	opponent, err := matchOpponent(ctx, s.Queries, match, currentUser.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	layout.Layout(l, "chess club", matchEl(match, currentUser, *opponent, board)).Render(w)
}

func matchEl(match api.ChessMatch, currentUser, opponent api.User, board *GameState) g.Node {
	elMatchID := fmt.Sprintf("match-%d", match.ID)
	return h.Div(h.ID(elMatchID),
		g.Attr("hx-get", link.ChessMatch(match.ID)),
		g.Attr("hx-trigger", "USER_UPDATE from:body"),
		g.Attr("hx-target", "#"+elMatchID),
		g.Attr("hx-select", "#"+elMatchID),
		g.Attr("hx-swap", "outerHTML"),
		matchContentEl(match, currentUser, opponent, board),
	)
}

func matchContentEl(match api.ChessMatch, currentUser, opponent api.User, board *GameState) g.Node {
	uiGameState := UIGameState{gameState: board, flip: match.BlackUserID == currentUser.ID}
	contentID := fmt.Sprintf("match-content-%d", match.ID)
	return h.Div(h.ID(contentID),
		h.H4(h.Style("padding-left: 1em; background:white; foreground:black"),
			g.Text(fmt.Sprintf("%s v %s", opponent.Username, currentUser.Username))),
		h.Div(h.Style("display:flex; gap:1em"),
			h.Div(h.ID("board-container"), h.Style("height: 80vh; width: 80vh;"),
				uiGameState,
			),
			h.Div(h.Style("flex:1; display:flex; flex-direction:column; gap:1em"),
				gameStatusEl(match, currentUser, opponent, board),
				h.Div(g.Text(uiGameState.gameState.Game.String())),
			),
		),
	)
}

func gameStatusEl(match api.ChessMatch, currentUser, opponent api.User, board *GameState) g.Node {
	if !board.Over() {
		turnName := usernameForColor(match, currentUser, opponent, board.Game.Position().Turn())
		return h.Div(h.Class("nes-text"), g.Text(fmt.Sprintf("%s to move", turnName)))
	}

	var msg string
	switch board.Game.Outcome() {
	case chess.WhiteWon:
		msg = usernameForColor(match, currentUser, opponent, chess.White) + " won"
	case chess.BlackWon:
		msg = usernameForColor(match, currentUser, opponent, chess.Black) + " won"
	case chess.Draw:
		msg = "Draw"
	default:
		msg = "Game over"
	}
	if label := methodLabel(board.Game.Method()); label != "" {
		msg += " by " + label
	}

	return h.Div(h.Style("display:flex; flex-direction:column; gap:1em; align-items:flex-start"),
		h.H2(h.Class("nes-text is-success"), g.Text(msg)),
		h.Button(h.Class("nes-btn is-primary"),
			g.Attr("hx-post", link.User(opponent.ID, "chess-challenge")),
			g.Text("Start a new game"),
		),
	)
}

func usernameForColor(match api.ChessMatch, currentUser, opponent api.User, color chess.Color) string {
	id := match.WhiteUserID
	if color == chess.Black {
		id = match.BlackUserID
	}
	if id == currentUser.ID {
		return currentUser.Username
	}
	return opponent.Username
}

func methodLabel(m chess.Method) string {
	switch m {
	case chess.Checkmate:
		return "checkmate"
	case chess.Stalemate:
		return "stalemate"
	case chess.Resignation:
		return "resignation"
	case chess.DrawOffer:
		return "agreement"
	case chess.ThreefoldRepetition, chess.FivefoldRepetition:
		return "repetition"
	case chess.FiftyMoveRule, chess.SeventyFiveMoveRule:
		return "the fifty-move rule"
	case chess.InsufficientMaterial:
		return "insufficient material"
	default:
		return ""
	}
}

func (s *service) renderMatchContent(w http.ResponseWriter, ctx context.Context, match api.ChessMatch, currentUser api.User, state *GameState) {
	opponent, err := matchOpponent(ctx, s.Queries, match, currentUser.ID)
	if err != nil {
		http.Error(w, "matchOpponent: "+err.Error(), http.StatusInternalServerError)
		return
	}
	_ = matchContentEl(match, currentUser, *opponent, state).Render(w)
}

func matchOpponent(ctx context.Context, qtx *api.Queries, match api.ChessMatch, userID int64) (*api.User, error) {
	opponentID := match.WhiteUserID
	if userID == match.WhiteUserID {
		opponentID = match.BlackUserID
	}
	opponent, err := qtx.UserByID(ctx, opponentID)
	if err != nil {
		return nil, fmt.Errorf("UserByID: %w", err)
	}
	return &opponent, nil
}
