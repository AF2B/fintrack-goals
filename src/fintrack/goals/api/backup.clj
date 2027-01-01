(ns fintrack.goals.api.backup
  "Everything that the service keeps about an owner, to take away and to bring
   back."
  (:require
   [borba.handlers.registry :as registry]
   [fintrack.goals.api.common :as common]
   [fintrack.goals.backup :as backup]
   [fintrack.goals.store :as store]
   [fintrack.result :as result]
   [fintrack.service.fields :as fields]
   [fintrack.service.http :as http]))

(def ^:private truth-text
  "Reads true or false from an address."
  (fields/reading {"true" true "false" false}))

(defmethod registry/handler :goals.backup/take
  [_ {:keys [database]}]
  (common/owned
   (fn [{:keys [owner]}]
     (http/ok (store/backup database owner)))))

(defmethod registry/handler-body :goals.backup/restore
  [_]
  {:kind :json :max-body-bytes (common/megabytes 64)})

(defmethod registry/handler :goals.backup/restore
  [_ {:keys [database]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt
      [{:keys [dry-run]} (http/query request
                                     {:dry-run (fields/default truth-text
                                                               false)})
       written           (http/body request backup/draft)
       content           (backup/check written)]
       (common/done (if dry-run
                      (store/try-restore database owner content)
                      (store/restore! database owner content)))))))
