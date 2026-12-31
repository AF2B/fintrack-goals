-- | Asks the ledger what a person has and spends.
module FinTrack.Goals.Ledger
  ( Ledger (..)
  , connect
  )
where

import Data.Aeson (FromJSON (..), withObject, (.:))
import Data.Map.Strict qualified as Map
import Data.Text (Text)
import FinTrack.Calendar (Month)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Category (Category)
import FinTrack.Goals.Budget (KnownCategory, Spending)
import FinTrack.Money (Cents)
import FinTrack.Service.Client qualified as Client
import FinTrack.Service.Http.Action (Action)
import FinTrack.Service.Http.Combinators (Owner)
import FinTrack.Service.Problem (Problem (..))

-- | What the plans need from the ledger.
data Ledger = Ledger
  { categories :: Owner -> Action [KnownCategory]
  -- ^ the removed ones too
  , spending :: Owner -> Month -> Action Spending
  }

-- | Reaches the ledger at an address.
connect :: Text -> IO Ledger
connect url = do
  client <- Client.new timeLimit url unavailable
  pure
    Ledger
      { categories = \owner -> Client.get client owner "/categories" []
      , spending = \owner month ->
          byCategory <$> Client.get client owner "/transactions" [("month", Calendar.renderMonth month)]
      }
 where
  timeLimit = 5
  byCategory (MonthOfEntries spent) = Map.fromList [(category, total) | Spent category total <- spent]
  unavailable = Problem{status = 502, code = "ledger_unavailable", title = "The entries cannot be read now"}

-- | The part of the answer that matters here.
newtype MonthOfEntries = MonthOfEntries [Spent]

data Spent = Spent Category Cents

instance FromJSON MonthOfEntries where
  parseJSON = withObject "Month" $ \fields -> MonthOfEntries <$> fields .: "spending"

instance FromJSON Spent where
  parseJSON = withObject "Spent" $ \fields -> Spent <$> fields .: "category" <*> fields .: "total_cents"
