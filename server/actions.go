package server

import (
	"log"
	"net/http"
	"strconv"
	"time"

	"umarbek.dev/dash/docker"
)

// the things a logged in visitor can do

func (s *Server) action(w http.ResponseWriter, r *http.Request) {
	c, ok := s.container(r.PathValue("name"))
	if !ok {
		fail(w, http.StatusNotFound, "no such container")
		return
	}
	act := r.PathValue("action")
	log.Println(act, c.Name)

	switch act {
	case "start", "stop", "restart":
		s.timeline.Note(c.Name, act, "from the dashboard", false)
		if err := s.docker.Act(c.ID, act); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		go s.refresh()
		reply(w, 200, map[string]bool{"ok": true})

	case "rebuild", "pull":
		if c.Service == "" {
			fail(w, http.StatusBadRequest, c.Name+" isn't part of a compose project")
			return
		}
		run := s.jobs.Rebuild
		if act == "pull" {
			run = s.jobs.Pull
		}
		job, err := run(c)
		if err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
		s.timeline.Note(c.Name, act, "from the dashboard", false)
		go s.finish(c.Name, act, job)
		reply(w, 200, map[string]string{"job": job.ID})

	default:
		fail(w, http.StatusNotFound, "unknown action")
	}
}

// finish waits for a rebuild or pull and puts how it went on the timeline
func (s *Server) finish(name, act string, job *docker.Job) {
	for !job.View().Done {
		time.Sleep(2 * time.Second)
	}
	if job.View().Failed {
		s.timeline.Note(name, act, "failed", true)
	} else {
		s.timeline.Note(name, act, "done", false)
	}
	s.refresh()
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	c, ok := s.container(r.PathValue("name"))
	if !ok {
		fail(w, http.StatusNotFound, "no such container")
		return
	}
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	out, err := s.docker.Logs(c.ID, min(max(lines, 50), 2000))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, 200, map[string]string{"logs": out})
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	job := s.jobs.Get(r.PathValue("id"))
	if job == nil {
		fail(w, http.StatusNotFound, "no such job")
		return
	}
	reply(w, 200, job.View())
}

func (s *Server) prune(w http.ResponseWriter, r *http.Request) {
	msg, err := s.docker.Prune()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	log.Println("prune:", msg)
	go s.checkDisk()
	reply(w, 200, map[string]string{"message": msg})
}

func (s *Server) testAlert(w http.ResponseWriter, r *http.Request) {
	if !s.alerts.enabled() {
		fail(w, http.StatusBadRequest, "no ntfy topic set (DASH_NTFY)")
		return
	}
	s.mu.RLock()
	host := s.machineName()
	s.mu.RUnlock()
	if err := s.alerts.send("", "test", "Test alert from "+host, "alerts reach this phone", "bell", "default"); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	reply(w, 200, map[string]string{"message": "sent"})
}

func (s *Server) checkUpdatesNow(w http.ResponseWriter, r *http.Request) {
	s.checkUpdates()
	go s.refresh()
	reply(w, 200, map[string]string{"message": "checked"})
}
