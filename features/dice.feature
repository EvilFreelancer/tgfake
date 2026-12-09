Feature: A person throws a dice in a chat
  A person can send a die, darts, a bowling ball, a basketball or football
  shot, or a slot machine. Telegram delivers the throw as a message with
  dice - the emoji and the value it landed on - and no text, and a forward
  keeps the value of the original throw next to its forward_origin. A test
  chooses the value, or lets the stand draw one in Telegram's range.

  Scenario: A throw in a group lands on the chosen value
    Given an offline Telegram stand
    When the person throws "🎲" showing 4 in a group
    Then the bot receives the dice "🎲" with the value 4 and no text
    And the group transcript shows the line "[1] alice: [dice 🎲 4]"

  Scenario: The stand draws the value of a throw
    Given an offline Telegram stand
    When the person throws "🎰" without a value
    Then the answer names a value from 1 to 64
    And the bot receives the dice "🎰" with that value

  Scenario: A forwarded throw keeps its value and its origin
    Given an offline Telegram stand
    When the person forwards a throw of "🎯" showing 6 by user 777
    Then the bot receives the dice "🎯" with the value 6 forwarded from user 777
