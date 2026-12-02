package discord6i

import (
	"context"
)

func (w *Worker) celebration(ctx context.Context, b *eventBatch) (Message, []mediaFile) {
	msg := b.message()
	var special bool
	if err := w.Store.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM discord6i_event_queue WHERE generation=$1 AND auction_id=$2 AND sequence BETWEEN $3 AND $4 AND event_type IN ('PLAYER_NOMINATED','PLAYER_SOLD','PLAYER_UNSOLD'))`, b.gen, b.auction, b.first, b.last).Scan(&special); err != nil {
		w.Metrics.Media.fallback.Add(1)
		return msg, nil
	}
	if !special {
		return msg, nil
	}
	rows, err := w.Store.Pool.Query(ctx, `SELECT e.sequence_number,e.event_type,COALESCE(p.auction_category,''),COALESCE(t.franchise_code,''),e.payload FROM auction_events e LEFT JOIN room_players rp ON rp.room_id=e.room_id AND rp.id::text=e.payload->>'room_player_id' LEFT JOIN players p ON p.id=rp.player_id LEFT JOIN teams t ON t.room_id=e.room_id AND t.id::text=e.payload->>'team_id' WHERE e.auction_id=$1 AND e.sequence_number<=$2 AND e.event_type IN ('PLAYER_NOMINATED','UNSOLD_PLAYER_NOMINATED','PLAYER_SOLD','PLAYER_UNSOLD') ORDER BY e.sequence_number`, b.auction, b.last)
	if err != nil {
		w.Metrics.Media.fallback.Add(1)
		return msg, nil
	}
	defer rows.Close()
	var es []celebrationEvent
	for rows.Next() {
		var e celebrationEvent
		if rows.Scan(&e.Seq, &e.Kind, &e.Category, &e.Team, &e.Payload) != nil {
			w.Metrics.Media.fallback.Add(1)
			return msg, nil
		}
		es = append(es, e)
	}
	if rows.Err() != nil {
		w.Metrics.Media.fallback.Add(1)
		return msg, nil
	}
	kinds := celebrationKinds(es, b.first, b.last)
	var files []mediaFile
	// Prioritise a record animation when compacting; all original text stays intact.
	for _, k := range kinds {
		if k == "record" {
			files = append(files, builtin("record.gif"))
			break
		}
	}
	for _, k := range kinds {
		if k != "record" && len(files) < 4 {
			files = append(files, builtin(k+".gif"))
		}
	}
	if len(files) > 0 {
		msg.Embeds[0].Image = &Thumbnail{"attachment://" + files[0].Name}
		msg.Embeds[0].Color = 0xC6A768
	}
	return msg, files
}
