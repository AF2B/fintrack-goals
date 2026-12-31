-- | The program of the service.
module Main (main) where

import Data.Text qualified as Text
import Data.Version (showVersion)
import FinTrack.Goals (program)
import FinTrack.Service.Program (runOne)
import Paths_fintrack_goals (version)

main :: IO ()
main = runOne release (program release)
 where
  release = Text.pack ("v" <> showVersion version)
