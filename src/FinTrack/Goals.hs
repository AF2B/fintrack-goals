-- | The plans of a person: goals to reach and budgets to respect.
module FinTrack.Goals
  ( program
  )
where

import Data.Proxy (Proxy (..))
import Data.Text (Text)
import FinTrack.Goals.Api (Api, Dependencies (..), api)
import FinTrack.Goals.Ledger qualified as Ledger
import FinTrack.Goals.Store qualified as Store
import FinTrack.Service (Common (..), commonSettings, start, today)
import FinTrack.Service.Database qualified as Database
import FinTrack.Service.Http (application)
import FinTrack.Service.Program (Program (..), migrate, serve)
import FinTrack.Service.Settings (Settings)
import FinTrack.Service.Settings qualified as Settings

-- | The service as a program.
program
  :: Text
  -- ^ the version
  -> Program
program version =
  Program
    { name = "goals"
    , summary = "Goals and budgets"
    , commands = [serve (answerRequests version), migrate Store.migrations]
    }

data GoalsSettings = GoalsSettings
  { common :: Common
  , database :: Text
  , ledger :: Text
  }

settings :: Settings GoalsSettings
settings =
  GoalsSettings
    <$> commonSettings ":8082" "127.0.0.1:9092"
    <*> Settings.required "DATABASE_URL" Database.address
    <*> Settings.withDefault "LEDGER_URL" "http://127.0.0.1:8081" Settings.url

answerRequests :: Text -> IO ()
answerRequests version = do
  chosen <- Settings.load settings
  ledger <- Ledger.connect chosen.ledger
  Database.withDatabase chosen.database $ \database ->
    start version timeLimit chosen.common $ \service ->
      pure
        ( application
            service
            (Proxy @Api)
            (api Dependencies{database, ledger, today = today chosen.common.zone})
        )
 where
  timeLimit = 30
