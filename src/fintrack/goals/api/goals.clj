(ns fintrack.goals.api.goals
  "Goals, the money put in them, and the spreadsheet of everything."
  (:require
   [borba.handlers.registry :as registry]
   [borba.railway :as railway]
   [fintrack.goals.api.common :as common]
   [fintrack.goals.goal :as goal]
   [fintrack.goals.spreadsheet :as spreadsheet]
   [fintrack.goals.spreadsheet.reading :as reading]
   [fintrack.goals.store :as store]
   [fintrack.identifier :as identifier]
   [fintrack.result :as result]
   [fintrack.service.fields :as fields]
   [fintrack.service.file :as file]
   [fintrack.service.http :as http]))

;; Goals

(defmethod registry/handler :goals.goal/list
  [_ {:keys [database clock]}]
  (common/owned
   (fn [{:keys [owner]}]
     (let [current (common/current-month clock)
           goals   (mapv #(goal/progress-of current %)
                         (store/goals database owner))]
       (http/ok {:goals   goals
                 :summary (goal/summarize
                           (store/received-in database owner current)
                           goals)})))))

(defmethod registry/handler :goals.goal/create
  [_ {:keys [database clock]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt
      [request-key (http/request-key request)
       written     (http/body request goal/draft)
       checked     (goal/check written)
       created     (store/create! database
                                  owner
                                  request-key
                                  (assoc checked
                                         :created-on (common/today clock)))]
       (http/created created)))))

(defmethod registry/handler :goals.goal/update
  [_ {:keys [database clock]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt [id      (common/id-of request)
                      written (http/body request goal/change)
                      checked (goal/check written)]
       (common/done (store/update! database
                                   owner
                                   id
                                   (common/current-month clock)
                                   checked))))))

(defmethod registry/handler :goals.goal/delete
  [_ {:keys [database]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt [id (common/id-of request)]
       (common/done (store/delete! database owner id))))))

;; Contributions

(defn- contribution-of
  "Returns the identifier of the contribution that the path has, or the
   failure. An empty one names nothing, and a backup with it could not be
   restored."
  [request]
  (result/attempt [id (http/path request :contribution fields/identifier)]
    (if (= identifier/nobody id)
      (railway/failure :not-found)
      id)))

(defmethod registry/handler :goals.contribution/list
  [_ {:keys [database]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt [goal-id (common/id-of request)
                      found   (store/contributions database owner goal-id)]
       (http/ok found)))))

(defmethod registry/handler :goals.contribution/create
  [_ {:keys [database clock]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt [goal-id (common/id-of request)
                      id      (contribution-of request)
                      written (http/body request goal/contribution-draft)]
       (common/done
        (store/contribute! database
                           owner
                           (assoc written
                                  :id id
                                  :goal-id goal-id
                                  :date (common/today clock))))))))

(defmethod registry/handler :goals.contribution/delete
  [_ {:keys [database]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt [goal-id (common/id-of request)
                      id      (contribution-of request)]
       (common/done (store/delete-contribution! database owner goal-id id))))))

;; The spreadsheet

(defmethod registry/handler :goals.file/export
  [_ {:keys [database]}]
  (common/owned
   (fn [{:keys [owner]}]
     (file/response {:file-name  "metas.xlsx"
                     :media-type file/excel
                     :purpose    :download
                     :content    (spreadsheet/write
                                  (store/goals database owner)
                                  (store/budgets database owner))}))))

(defmethod registry/handler-body :goals.file/import
  [_]
  {:kind :bytes :max-body-bytes (common/megabytes 32)})

(defmethod registry/handler :goals.file/import
  [_ {:keys [database ledger clock]}]
  (common/owned
   (fn [{:keys [owner body-bytes] :as request}]
     (result/attempt [categories ((:categories ledger) request)
                      content    (reading/read-from categories
                                                    (common/today clock)
                                                    body-bytes)]
       (common/done (store/import-all! database owner content))))))
