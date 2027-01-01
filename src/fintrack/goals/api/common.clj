(ns fintrack.goals.api.common
  "What every group of routes needs to answer."
  (:require
   [borba.railway :as railway]
   [fintrack.calendar :as calendar]
   [fintrack.result :as result]
   [fintrack.service.fields :as fields]
   [fintrack.service.http :as http]
   [fintrack.service.problem :as problem])
  (:import
   (java.time Clock LocalDate)))

(set! *warn-on-reflection* true)

(def ^:private megabyte (* 1024 1024))

(defn megabytes
  "Returns how many bytes some megabytes have.
   - size: how many megabytes"
  [size]
  (* size megabyte))

(defn today
  "Returns the day where the owners live.
   - clock: the clock of the service"
  [^Clock clock]
  (LocalDate/now clock))

(defn current-month
  "Returns the month where the owners live.
   - clock: the clock of the service"
  [clock]
  (calendar/month-of (today clock)))

;; Answering

(def ^:private conflict-status 409)

(defn- conflict
  [code title]
  (problem/refuse (problem/problem conflict-status code title)))

(defn- explain
  "Returns the failure that tells the caller why a rule refused a change."
  [{:keys [error] :as reason}]
  (case error
    :not-found       (problem/refuse problem/not-found)
    :invalid         (problem/invalid-fields (:fields reason))
    :invalid-lines   (problem/invalid-lines (:lines reason))
    :goal-completed  (conflict "goal_completed"
                               "The goal has nothing left to save")
    :goal-changed    (conflict "goal_changed"
                               (str "The saved amount changed since the goal"
                                    " was read"))
    :already-sent    (conflict "already_sent"
                               (str "The same request was recorded with other"
                                    " values"))
    :nothing-to-copy (conflict "nothing_to_copy"
                               (str "No earlier month has a limit that this one"
                                    " lacks"))))

(defn owned
  "Returns a handler for somebody, as `http/owned`, whose action may also return
   a failure of the rules.
   - action: a function of the request that returns a response or a failure"
  [action]
  (http/owned
   (fn [request]
     (let [answer (action request)
           reason (when (railway/left? answer) (railway/unwrap answer))]
       (if (:error reason)
         (explain reason)
         answer)))))

(defn done
  "Returns the answer of a change that has nothing to tell, or its failure.
   - change: what the change returned"
  [change]
  (result/attempt [_ change]
    http/done))

;; Reading

(defn id-of
  "Returns the identifier that the path has, or the failure.
   - request: the request"
  [request]
  (http/path request :id fields/identifier))

(defn month-of
  "Returns the month that the path has, or the failure.
   - request: the request"
  [request]
  (http/path request :month fields/month))
